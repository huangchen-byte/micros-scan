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

	bannerText         string
	bannerIsErr        bool
	dialogBusy         bool
	monitorWarnOpen    bool
	monitorWarnMessage string
	monitorStopping    atomic.Bool

	dirCount dirCountState

	recordStatusFilter string
	recordsPager       pagination.State
	recordsCache       dashboardRecordsCache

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
		theme:        themeForMode(cfg.App.DarkMode),
		recordsPager: pagination.State{Page: 1, PageSize: defaultListPageSize},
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
// When any required setting is empty, it switches to the settings page, opens a warning modal,
// and returns false without starting the monitor.
func (m *Model) StartMonitor() bool {
	if m.monitorStopping.Load() {
		return false
	}
	if missing := m.missingRequiredMonitorFields(); len(missing) > 0 {
		m.activeTab = TabSettings
		m.settings.activeCategory = settingsCatListen
		m.settings.searchQuery = ""
		m.monitorWarnMessage = fmt.Sprintf(
			"以下必填项为空：%s。\n请先在「配置管理 - 监听与上传」中补充完整后再开启监控。",
			strings.Join(missing, "、"),
		)
		m.monitorWarnOpen = true
		m.clearErrorBanner()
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
		return gfx.DarkTheme()
	}
	return gfx.LightTheme()
}

var appStyles = ui.Styles{
	Switch: microsSwitchRecipe,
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

// WindowBorderColor returns the active theme's background color for Windows 11
// custom-titlebar DWM border so switching light/dark updates the outer border live.
func (m *Model) WindowBorderColor() app.Color {
	bg := m.theme.Background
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

	ui.Column().Fill().Children(func() {
		// Integrated custom titlebar strip: draggable across empty space, aligned with native/Viva window controls.
		ui.Row().FillWidth().Height(TitlebarHeight).
			PadLeft(16 + leading).PadRight(12 + trailing).
			Background(theme.Background).
			Items(ui.Center).Gap(10).
			MovesWindow().
			Children(func() {
				ui.Row().Items(ui.Center).Gap(8).Shrink(0).Children(func() {
					ui.Text("Micros Scan").FontSize(15).Weight(gfx.WeightSemibold)
					if m.appVersion != "" {
						rim := theme.Foreground
						rim.Alpha *= 0.12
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
				ui.Spacer()
				m.renderHeaderBadges()
			})

		ui.Divider()

		ui.Column().Fill().PadX(16).PadTop(12).PadBottom(16).Gap(12).Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(12).Children(func() {
				ui.Tabs(&m.activeTab, appTabs, appTabLabel)
			})

			if m.bannerText != "" {
				bg := theme.Muted
				fg := theme.Foreground
				if m.bannerIsErr {
					fg = theme.Danger
				}
				ui.Row().FillWidth().Pad(8).Radius(theme.Metrics.RadiusControl).Background(bg).Items(ui.Center).Gap(8).Children(func() {
					ui.Text(m.bannerText).Color(fg).Grow(1)
					if ui.Button("关闭提示").Ghost().Small().Clicked() {
						m.bannerText = ""
					}
				})
			}

			ui.Divider()

			if m.activeTab == TabSettings {
				m.renderSettingsView()
			} else {
				ui.Scroll().Fill().Children(func() {
					switch m.activeTab {
					case TabDashboard:
						m.renderDashboard()
					case TabDebug:
						m.renderDebugView()
					case TabLogs:
						m.renderLogsView()
					}
				})
			}
		})
	})

	ui.Modal(&m.monitorWarnOpen, "无法开启监控", ui.ModalSpec{Width: 440}, func() {
		ui.Wrap(m.monitorWarnMessage).FontSize(13)
	}, func() {
		if ui.Button("知道了").Primary().Clicked() {
			m.monitorWarnOpen = false
		}
	})

	ui.Modal(&m.settings.allowedExtModalOpen, "修改允许扩展名", ui.ModalSpec{Width: 460}, func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			ui.Wrap("请找系统管理员确认是否已新增支持对应格式，避免上传失败").FontSize(13)
			ui.TextField(&m.settings.allowedExtDraft, "允许扩展名输入框", ".jpg, .png").FillWidth()
		})
	}, func() {
		if ui.Button("暂不修改").Outline().Clicked() {
			m.settings.allowedExtModalOpen = false
		}
		if ui.Button("确认修改").Primary().Clicked() {
			m.settings.allowedExtensions = m.settings.allowedExtDraft
			m.settings.allowedExtModalOpen = false
			m.saveSettings(false)
		}
	})

	renderToastsBelowTitlebar(&m.toaster, TitlebarHeight)
}

func (m *Model) renderHeaderBadges() {
	if m.monitorStopping.Load() {
		ui.Badge("正在停止...").Secondary()
	} else if m.deps.Manager != nil && m.deps.Manager.Running() {
		ui.Badge("监控运行中").Success()
	} else {
		ui.Badge("监控已停止").Secondary()
	}

	if m.deps.Pipeline != nil && m.deps.Pipeline.QRAvailable() {
		ui.Badge("识别引擎就绪").Primary()
	} else {
		ui.Badge("识别引擎降级").Danger()
	}

	if m.deps.HTTP != nil && m.deps.HTTP.Running() {
		ui.Badge("HTTP 调试开启").Primary()
	} else {
		ui.Badge("HTTP 调试关闭").Secondary()
	}

	theme := ui.PageTheme()
	hoverBg := theme.Foreground
	hoverBg.Alpha = 0.08
	pressedBg := theme.Foreground
	pressedBg.Alpha = 0.14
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
		Hover(ui.Look{}.Background(hoverBg)).
		Pressed(ui.Look{}.Background(pressedBg)).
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
