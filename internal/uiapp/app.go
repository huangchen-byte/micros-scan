package uiapp

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/pagination"

	"micros-scan/internal/appctrl"
	"micros-scan/internal/config"
	"micros-scan/internal/logging"
	"micros-scan/internal/recognizer"
	"micros-scan/internal/service"
	"micros-scan/internal/uploader"
	"micros-scan/internal/version"
)

// Tab identifies the active page section in the desktop UI.
type Tab uint8

const (
	TabDashboard Tab = iota
	TabDebug
	TabSettings
	TabLogs
)

// MonitorService defines the service operations required by the UI.
type MonitorService interface {
	Running() bool
	Start(ctx context.Context) error
	Stop()
	UpdateConfig(cfg *config.Config)
	RecordsVersion() (uint64, service.Stats)
	Snapshot() ([]service.TaskRecord, service.Stats)
	PendingFileCount() int64
	EnsureArchiveDir(status service.TaskStatus) (string, error)
}

// ConfigController defines the authoritative configuration and commit operations required by the UI.
type ConfigController interface {
	Config() *config.Config
	ConfigPath() string
	ApplyConfig(next *config.Config) (*config.Config, error)
	SetDarkMode(dark bool) (*config.Config, error)
}

// HTTPController defines the local HTTP debug server operations required by the UI.
type HTTPController interface {
	Running() bool
	Addr() string
	Start(cfg config.HTTPConfig) error
	Stop(ctx context.Context) error
}

// Deps holds all runtime dependencies injected into the UI Model.
type Deps struct {
	Controller    ConfigController
	Manager       MonitorService
	Pipeline      *recognizer.Pipeline
	HTTP          HTTPController
	LogBuffer     *logging.RingBuffer
	Platform      PlatformOps
	TestUploadURL func(ctx context.Context, targetURL string, connectTimeout, readTimeout time.Duration) (uploader.ProbeResult, error)
	OnInvalidate  func()
	AppVersion    string
}

type dirCountState struct {
	mu          sync.Mutex
	busy        bool
	dir         string
	extKey      string
	count       int64
	lastChecked time.Time
}

// Model holds all UI state for Micros Scan.
type Model struct {
	deps Deps

	appVersion string
	activeTab  Tab
	darkMode   bool
	theme      gfx.Theme

	bannerText      string
	bannerIsErr     bool
	dialogBusy      bool
	monitorStopping atomic.Bool

	dirCount dirCountState

	recordStatusFilter string
	recordsPager       pagination.State
	recordsCache       dashboardRecordsCache
	expandedRecords    map[string]bool
	recordDetailSel    ui.TextSelectionState
	expandedLogs       map[int]bool
	logDetailSel       ui.TextSelectionState

	debug    debugState
	settings settingsForm
	logs     logsState
	toaster  ui.Toaster
}

// NewModel initializes a Model from deps (using safe defaults for omitted fields).
func NewModel(deps ...Deps) *Model {
	var d Deps
	if len(deps) > 0 {
		d = deps[0]
	}
	if d.Controller == nil {
		d.Controller = appctrl.New(appctrl.Options{
			Config:   config.Default(),
			Monitor:  d.Manager,
			Pipeline: d.Pipeline,
		})
	}
	cfg := d.Controller.Config()
	if d.Platform == nil {
		d.Platform = NativePlatformOps{}
	}
	if d.TestUploadURL == nil {
		d.TestUploadURL = uploader.TestEndpoint
	}
	if d.LogBuffer == nil {
		d.LogBuffer = logging.NewRingBuffer(200)
	}
	if d.Pipeline == nil {
		d.Pipeline = recognizer.NewPipeline(nil, nil, cfg, nil)
	}

	appVer := version.Normalize(d.AppVersion)
	if appVer == "" {
		appVer = version.Display()
	}

	m := &Model{
		deps:         d,
		appVersion:   appVer,
		activeTab:    TabDashboard,
		darkMode:     cfg.App.DarkMode,
		theme:           themeForMode(cfg.App.DarkMode),
		recordsPager:    pagination.State{Page: 1, PageSize: defaultListPageSize},
		expandedRecords: make(map[string]bool),
		expandedLogs:    make(map[int]bool),
		debug: debugState{
			mode:       debugModePipeline,
			cropWidth:  float64(recognizer.DefaultDebugCrop.Dx()),
			cropHeight: float64(recognizer.DefaultDebugCrop.Dy()),
		},
		logs: logsState{
			levelFilter: "ALL",
			pager:       pagination.State{Page: 1, PageSize: defaultListPageSize},
		},
		toaster: ui.Toaster{
			Position: ui.ToastTopRight,
			Timeout:  2 * time.Second,
			Limit:    3,
		},
	}
	m.debug.initControls()
	m.settings.initControls()
	m.settings.loadFromConfig(cfg)
	return m
}

func (m *Model) activeConfig() *config.Config {
	return m.deps.Controller.Config()
}

func (m *Model) setBanner(msg string, isErr bool) {
	if m.bannerText == msg && m.bannerIsErr == isErr {
		return
	}
	m.bannerText = msg
	m.bannerIsErr = isErr
	if m.deps.OnInvalidate != nil {
		m.deps.OnInvalidate()
	}
}

func (m *Model) clearErrorBanner() {
	if m.bannerIsErr {
		m.setBanner("", false)
	}
}

func (m *Model) showSuccessToast(title string) {
	m.toaster.ShowConfig(title, "", ui.ToastSuccess, ui.ToastConfig{
		Timeout:   2 * time.Second,
		HideClose: true,
	})
	if m.deps.OnInvalidate != nil {
		m.deps.OnInvalidate()
	}
}

func (m *Model) copyPathToClipboard(path, label string) {
	p := strings.TrimSpace(path)
	if p == "" || m.deps.Platform == nil {
		return
	}
	if err := m.deps.Platform.CopyText(p); err != nil {
		m.setBanner("复制"+label+"失败: "+err.Error(), true)
		return
	}
	m.showSuccessToast("复制成功")
}

func (m *Model) missingRequiredMonitorFields() []string {
	cfg := m.activeConfig()
	if cfg == nil {
		return []string{"监听目录", "远程上传地址"}
	}
	var missing []string
	if strings.TrimSpace(cfg.Listen.ReadPath) == "" {
		missing = append(missing, "监听目录")
	}
	if strings.TrimSpace(cfg.Listen.EffectiveUploadURL()) == "" {
		missing = append(missing, "远程上传地址")
	}
	return missing
}

// StartMonitor validates required monitor settings before starting the monitor service.
// When any required setting is empty, it switches directly to the listen settings tab
// without blocking the user with a modal dialog.
func (m *Model) StartMonitor() bool {
	if m.monitorStopping.Load() {
		return false
	}
	if missing := m.missingRequiredMonitorFields(); len(missing) > 0 {
		m.activeTab = TabSettings
		m.settings.activeCategory = settingsCatListen
		m.settings.searchQuery = ""
		m.setBanner("启动监控前请先补全必填项："+strings.Join(missing, "、"), true)
		if m.deps.OnInvalidate != nil {
			m.deps.OnInvalidate()
		}
		return false
	}
	if m.deps.Manager == nil {
		m.setBanner("监控服务未初始化", true)
		return false
	}
	if err := m.deps.Manager.Start(context.Background()); err != nil {
		m.setBanner("启动监控失败: "+err.Error(), true)
		return false
	}
	m.clearErrorBanner()
	m.triggerUploadURLTest()
	return true
}

// StopMonitor stops the monitor asynchronously so the UI thread never blocks while
// in-flight tasks finish.
func (m *Model) StopMonitor() {
	if m.deps.Manager == nil {
		return
	}
	if !m.monitorStopping.CompareAndSwap(false, true) {
		return
	}
	m.clearErrorBanner()
	invalidate := m.deps.OnInvalidate
	if invalidate != nil {
		invalidate()
	}
	mgr := m.deps.Manager
	go func() {
		defer func() {
			m.monitorStopping.Store(false)
			if invalidate != nil {
				invalidate()
			}
		}()
		mgr.Stop()
	}()
}

// TitlebarHeight is the logical height of the integrated custom titlebar strip.
const TitlebarHeight float32 = 44

func themeForMode(dark bool) gfx.Theme {
	if dark {
		t := gfx.DarkTheme()
		t.Background = gfx.RGB(12, 12, 14)
		t.Card = gfx.RGB(24, 24, 27)
		t.CardElevated = gfx.RGB(32, 32, 36)
		t.Secondary = gfx.RGB(39, 39, 44)
		t.Muted = gfx.RGB(35, 35, 40)
		t.Border = gfx.RGBA(255, 255, 255, 0.08)
		t.Input = gfx.RGBA(255, 255, 255, 0.14)
		t.Success = gfx.RGB(74, 222, 128)
		t.Warning = gfx.RGB(251, 191, 36)
		t.Danger = gfx.RGB(248, 113, 113)
		t.Info = gfx.RGB(56, 189, 248)
		t.Metrics.RadiusControl = 8
		t.Metrics.RadiusSurface = 12
		return t
	}
	t := gfx.LightTheme()
	t.Background = gfx.RGB(245, 245, 247)
	t.Card = gfx.RGB(255, 255, 255)
	t.CardElevated = gfx.RGB(244, 244, 246)
	t.Secondary = gfx.RGB(237, 237, 240)
	t.Muted = gfx.RGB(232, 232, 237)
	t.Border = gfx.RGBA(15, 23, 42, 0.08)
	t.Input = gfx.RGBA(15, 23, 42, 0.12)
	t.Success = gfx.RGB(21, 128, 61)
	t.Warning = gfx.RGB(180, 83, 9)
	t.Danger = gfx.RGB(220, 38, 38)
	t.Info = gfx.RGB(3, 105, 161)
	t.Metrics.RadiusControl = 8
	t.Metrics.RadiusSurface = 12
	return t
}

var appStyles = ui.Styles{
	Button:    microsButtonRecipe,
	TextEntry: microsTextEntryRecipe,
	Select:    microsSelectRecipe,
	Switch:    microsSwitchRecipe,
}

// Styles returns page-wide control recipes for ui.PageConfig.
func (m *Model) Styles() *ui.Styles {
	return &appStyles
}

// Theme returns the pointer to the model's active Viva theme for ui.PageConfig.
func (m *Model) Theme() *gfx.Theme {
	return &m.theme
}

func (m *Model) setDarkMode(dark bool) {
	m.darkMode = dark
	m.theme = themeForMode(dark)
	m.settings.darkMode = dark
}

func (m *Model) applyThemeFromToggle() {
	m.theme = themeForMode(m.darkMode)
	m.settings.darkMode = m.darkMode
	_, _ = m.deps.Controller.SetDarkMode(m.darkMode)
	if m.deps.OnInvalidate != nil {
		m.deps.OnInvalidate()
	}
}

// WindowControlsStyle returns the window control style matched to the model's active theme.
func (m *Model) WindowControlsStyle() app.WindowControlsStyle {
	return windowControlsStyleFor(m.theme)
}

// WindowBorderColor returns the active theme's titlebar card color for Windows 11
// custom-titlebar DWM border so switching light/dark updates the outer border live.
func (m *Model) WindowBorderColor() app.Color {
	bg := m.theme.Card
	return app.Color{
		Red:   float64(bg.Red),
		Green: float64(bg.Green),
		Blue:  float64(bg.Blue),
		Alpha: float64(bg.Alpha),
	}
}

var appTabs = []Tab{TabDashboard, TabDebug, TabSettings, TabLogs}

func appTabLabel(t Tab) string {
	switch t {
	case TabDashboard:
		return "监控台"
	case TabDebug:
		return "识别调试"
	case TabSettings:
		return "配置管理"
	case TabLogs:
		return "实时日志"
	default:
		return ""
	}
}

// Page renders the root Micros Scan UI on every Viva paint pass.
func (m *Model) Page() {
	if m.deps.OnInvalidate == nil {
		if inv := ui.CurrentPage().GetInvalidator(); inv != nil {
			m.deps.OnInvalidate = inv.Invalidate
		}
	}
	theme := ui.PageTheme()

	leading, trailing := ui.TitlebarInsets()

	ui.Column().Fill().Background(theme.Background).Children(func() {
		// Single-row integrated custom titlebar strip (44px): brand + inline tabs + conditional status chips.
		ui.Row().FillWidth().Height(TitlebarHeight).
			PadLeft(16 + leading).PadRight(12 + trailing).
			Background(theme.Card).
			Items(ui.Center).Gap(10).
			MovesWindow().
			Children(func() {
				ui.Row().Items(ui.Center).Gap(8).Shrink(0).Children(func() {
					ui.Text("Micros Scan").FontSize(15).Weight(gfx.WeightSemibold)
					if m.appVersion != "" {
						rim := theme.Foreground
						rim.Alpha *= 0.10
						ui.Row().
							PadX(7).
							PadY(2).
							Radius(gfx.RadiusFull).
							Background(theme.Muted).
							Border(1, rim).
							Items(ui.Center).
							Shrink(0).
							Children(func() {
								ui.Text(m.appVersion).
									FontSize(11).
									Weight(gfx.WeightMedium).
									Muted()
							})
					}
				})

				ui.Container().Width(1).Height(16).Background(theme.Border).Shrink(0)

				ui.Row().Height(TitlebarHeight).Items(ui.Stretch).Gap(2).Shrink(0).Children(func() {
					for _, tab := range appTabs {
						active := m.activeTab == tab
						label := appTabLabel(tab)
						fg := theme.MutedForeground
						weight := gfx.WeightMedium
						if active {
							fg = theme.Foreground
							weight = gfx.WeightSemibold
						}
						ui.TabBase(&m.activeTab, tab, label).
							Height(TitlebarHeight).
							PadX(10).
							Items(ui.Center).
							Justify(ui.Center).
							Focus(ui.Look{}.Ring(2, theme.Ring)).
							Children(func() {
								ui.Stack().FillHeight().Children(func() {
									ui.Row().FillHeight().Items(ui.Center).Children(func() {
										ui.Text(label).FontSize(13).Weight(weight).Color(fg)
									})
									if active {
										ui.Row().FillWidth().Height(TitlebarHeight).Items(ui.End).Children(func() {
											ui.Container().FillWidth().Height(2).Radius(1).Background(theme.Foreground)
										})
									}
								})
							})
					}
				})

				ui.Spacer()
				m.renderHeaderBadges()
			})

		ui.Divider()

		ui.Scroll().Fill().Children(func() {
			ui.Column().FillWidth().PadX(16).PadTop(16).PadBottom(20).Gap(16).Children(func() {
				if m.bannerText != "" {
					bg := theme.CardElevated
					fg := theme.Foreground
					if m.bannerIsErr {
						bg, fg, _ = statusPillPalette(*theme, pillDanger)
					}
					ui.Row().FillWidth().PadX(12).PadY(8).Radius(theme.Metrics.RadiusControl).Background(bg).Items(ui.Center).Gap(8).Children(func() {
						ui.Wrap(m.bannerText).FontSize(settingDescFontSize).Color(fg).Grow(1)
						if ui.Button("关闭提示").Ghost().Small().Clicked() {
							m.bannerText = ""
						}
					})
				}

				switch m.activeTab {
				case TabDashboard:
					m.renderDashboard()
				case TabDebug:
					m.renderDebugView()
				case TabSettings:
					m.renderSettingsView()
				case TabLogs:
					m.renderLogsView()
				}
			})
		})
	})

	renderToastsBelowTitlebar(&m.toaster, TitlebarHeight)
}

func (m *Model) renderHeaderBadges() {
	if m.monitorStopping.Load() {
		statusPill(pillMuted, "停止中...")
	} else if m.deps.Manager != nil && m.deps.Manager.Running() {
		statusPill(pillSuccess, "运行中")
	} else {
		statusPill(pillMuted, "已停止")
	}

	if m.deps.Pipeline != nil && !m.deps.Pipeline.QRAvailable() {
		statusPill(pillDanger, "引擎降级")
	}

	if m.deps.HTTP != nil && m.deps.HTTP.Running() {
		port := m.activeConfig().HTTP.Port
		statusPill(pillInfo, fmt.Sprintf("HTTP :%d", port))
	}

	theme := ui.PageTheme()
	icon := themeMoonIcon
	tip := "切换到暗色模式"
	if m.darkMode {
		icon = themeSunIcon
		tip = "切换到亮色模式"
	}
	if ui.ButtonBase(tip).
		Width(28).
		Height(28).
		Radius(theme.Metrics.RadiusControl).
		Items(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Hover(ui.Look{}.Opacity(0.75)).
		Pressed(ui.Look{}.Opacity(0.55)).
		Focus(ui.Look{}.Ring(3, theme.Ring)).
		Tooltip(tip).
		TooltipOn(ui.TooltipBottom).
		Children(func() {
			ui.Icon(icon).Size(16, 16).Color(theme.MutedForeground)
		}).Clicked() {
		m.darkMode = !m.darkMode
		m.applyThemeFromToggle()
	}
}
