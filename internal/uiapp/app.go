package uiapp

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/pagination"

	"micros-scan/internal/config"
	"micros-scan/internal/logging"
	"micros-scan/internal/recognizer"
	"micros-scan/internal/recognizer/barcode"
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
	Snapshot() ([]service.TaskRecord, service.Stats)
	RetryRecord(id string) error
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
	Config         *config.Config
	ConfigPath     string
	Manager        MonitorService
	Pipeline       *recognizer.Pipeline
	HTTP           HTTPController
	LogBuffer      *logging.RingBuffer
	Platform       PlatformOps
	SaveConfig     func(path string, cfg *config.Config) error
	SetAutoStart   func(enabled bool) error
	TestUploadURL  func(ctx context.Context, targetURL string, connectTimeout, readTimeout time.Duration) (uploader.ProbeResult, error)
	OnConfigChange func(cfg *config.Config)
	OnInvalidate   func()
	AppVersion     string
}

type uploadTestState struct {
	mu      sync.Mutex
	seq     uint64
	busy    bool
	hasRes  bool
	ok      bool
	message string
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

	allowedExtModalOpen bool
	allowedExtDraft     string

	uploadTest uploadTestState
	dirCount   dirCountState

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
	if d.Config == nil {
		d.Config = config.Default()
	}
	if d.ConfigPath == "" {
		d.ConfigPath = config.DefaultConfigPath()
	}
	if d.Platform == nil {
		d.Platform = NativePlatformOps{}
	}
	if d.SaveConfig == nil {
		d.SaveConfig = config.Save
	}
	if d.TestUploadURL == nil {
		d.TestUploadURL = uploader.TestEndpoint
	}
	if d.LogBuffer == nil {
		d.LogBuffer = logging.NewRingBuffer(200)
	}
	if d.Pipeline == nil {
		bar := barcode.NewRecognizer(d.Config.Barcode.Formats, d.Config.Barcode.TryHarder, nil)
		d.Pipeline = recognizer.NewPipeline(nil, bar, d.Config, nil)
	}

	appVer := strings.TrimSpace(d.AppVersion)
	if appVer == "" {
		appVer = version.Display()
	} else if strings.HasPrefix(appVer, "v") || strings.HasPrefix(appVer, "V") {
		appVer = "v" + appVer[1:]
	} else {
		appVer = "v" + appVer
	}

	m := &Model{
		deps:         d,
		appVersion:   appVer,
		activeTab:    TabDashboard,
		darkMode:     d.Config.App.DarkMode,
		theme:        themeForMode(d.Config.App.DarkMode),
		recordsPager: pagination.State{Page: 1, PageSize: defaultListPageSize},
		debug: debugState{
			mode:       debugModePipeline,
			cropWidth:  600,
			cropHeight: 650,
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
	m.settings.loadFromConfig(d.Config)
	return m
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
	if m.deps.Config == nil {
		return []string{"监听目录", "远程上传地址"}
	}
	var missing []string
	if strings.TrimSpace(m.deps.Config.Listen.ReadPath) == "" {
		missing = append(missing, "监听目录")
	}
	if strings.TrimSpace(m.deps.Config.Listen.EffectiveUploadURL()) == "" {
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
	if m.deps.Config != nil {
		next := m.deps.Config.Clone()
		next.App.DarkMode = m.darkMode
		if err := m.deps.SaveConfig(m.deps.ConfigPath, next); err == nil {
			m.deps.Config = next
			if m.deps.OnConfigChange != nil {
				m.deps.OnConfigChange(next)
			}
		}
	}
	if m.deps.OnInvalidate != nil {
		m.deps.OnInvalidate()
	}
}

func windowControlsStyleFor(theme gfx.Theme) app.WindowControlsStyle {
	fg := theme.Foreground
	return app.WindowControlsStyle{
		Foreground: fg,
		Hover:      gfx.Color{Red: fg.Red, Green: fg.Green, Blue: fg.Blue, Alpha: 0.08},
		Pressed:    gfx.Color{Red: fg.Red, Green: fg.Green, Blue: fg.Blue, Alpha: 0.14},
		Minimize:   "最小化",
		Maximize:   "最大化",
		Restore:    "还原",
		CloseName:  "关闭",
	}
}

// WindowControlsStyle returns the Viva-drawn minimize/maximize/close button style
// matched to the default light theme with Chinese accessibility labels.
func WindowControlsStyle() app.WindowControlsStyle {
	return windowControlsStyleFor(gfx.LightTheme())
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

	ui.Modal(&m.allowedExtModalOpen, "修改允许扩展名", ui.ModalSpec{Width: 460}, func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			ui.Wrap("请找系统管理员确认是否已新增支持对应格式，避免上传失败").FontSize(13)
			ui.TextField(&m.allowedExtDraft, "允许扩展名输入框", ".jpg, .png").FillWidth()
		})
	}, func() {
		if ui.Button("暂不修改").Outline().Clicked() {
			m.allowedExtModalOpen = false
		}
		if ui.Button("确认修改").Primary().Clicked() {
			m.settings.allowedExtensions = m.allowedExtDraft
			m.allowedExtModalOpen = false
			m.saveSettings(false)
		}
	})

	renderToastsBelowTitlebar(&m.toaster, TitlebarHeight)
}

func renderToastsBelowTitlebar(t *ui.Toaster, topOffset float32) {
	base.CurrentPage().Toasts(t, func(t *ui.Toaster, scope gfx.Scope) {
		frame := base.CurrentFrame()
		canvas := frame.Surface
		t.SetActed(0)
		if canvas == nil || len(t.GetToasts()) == 0 {
			return
		}
		queue := t.QueuePtr()
		queue.Timeout, queue.Limit = t.Timeout, t.Limit
		now := ui.ClockEpoch.Add(canvas.Now())
		if id, ok := canvas.ClickTarget(); ok {
			if at, inside := id.In(scope); inside && at%3 != 0 {
				if at%3 == ui.ToastAction {
					t.SetActed(ui.ToastID(at / 3))
				}
				t.Close(ui.ToastID(at / 3))
			}
		}
		for {
			id, ok := queue.Expire(now)
			if !ok {
				break
			}
			at, _ := id.In(scope)
			t.Close(ui.ToastID(at / 3))
		}
		for i := 0; i < len(t.GetToasts()); i++ {
			item := &t.GetToasts()[i]
			if item.GetShown() {
				continue
			}
			evicted, ok := queue.AddFor(t.ID(item.GetN()), now, item.Kind == ui.ToastLoading, item.GetTimeout())
			item.SetShown(ok)
			if at, inside := evicted.In(scope); inside {
				t.Close(ui.ToastID(at / 3))
				i--
			}
		}
		held := false
		if at, ok := canvas.Hovered().In(scope); ok && at > 0 {
			held = true
		}
		if at, ok := canvas.Focused().In(scope); ok && at > 0 {
			held = true
		}
		t.SetStack(t.GetStack()[:0])
		for i := len(t.GetToasts()) - 1; i >= 0; i-- {
			item := &t.GetToasts()[i]
			if held {
				queue.Pause(t.ID(item.GetN()), now)
			} else {
				queue.Resume(t.ID(item.GetN()), now)
			}
			var dismiss gfx.ID
			if !item.GetHideClose() {
				dismiss = scope.At(int(item.GetN())*3 + ui.ToastClose)
			}
			toast := components.SonnerToast{
				Snapshot: components.ToastSnapshot{
					Title:       item.GetTitle(),
					Description: item.GetDescription(),
					Type:        toastKindComponent(item.Kind),
					SwipeX:      t.SwipeX(ui.ToastID(item.GetN())),
				},
				Scope:     t.ID(item.GetN()),
				DismissID: dismiss,
			}
			if item.GetAction() != "" {
				toast.ActionID, toast.ActionLabel = scope.At(int(item.GetN())*3+ui.ToastAction), item.GetAction()
			}
			t.SetStack(append(t.GetStack(), toast))
		}
		viewport := frame.GetBounds()
		if topOffset > 0 && viewport.Height > topOffset {
			viewport.Y += topOffset
			viewport.Height -= topOffset
		}
		components.PaintSonner(canvas, frame.Palette, viewport, t.GetStack(), components.SonnerOptions{
			Layer:    ui.ToastLayer,
			Expanded: held || t.Expanded,
			Position: components.ToastPosition(t.Position),
			Limit:    t.Limit,
		})
		if deadline, ok := queue.NextDeadline(); ok {
			canvas.RequestFrameIn(max(deadline.Sub(now), time.Millisecond))
		}
	})
}

func toastKindComponent(kind ui.ToastKind) components.ToastType {
	switch kind {
	case ui.ToastSuccess:
		return components.ToastSuccess
	case ui.ToastInfo:
		return components.ToastInfo
	case ui.ToastWarning:
		return components.ToastWarning
	case ui.ToastError:
		return components.ToastError
	case ui.ToastLoading:
		return components.ToastLoading
	default:
		return components.ToastDefault
	}
}

var themeSunIcon = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		// Center circle (cx=12, cy=12, r=4)
		gfx.MoveTo(16, 12),
		gfx.CubicTo(16, 14.209, 14.209, 16, 12, 16),
		gfx.CubicTo(9.791, 16, 8, 14.209, 8, 12),
		gfx.CubicTo(8, 9.791, 9.791, 8, 12, 8),
		gfx.CubicTo(14.209, 8, 16, 9.791, 16, 12),
		gfx.ClosePath(),
		// 8 rays
		gfx.MoveTo(12, 2), gfx.LineTo(12, 4),
		gfx.MoveTo(12, 20), gfx.LineTo(12, 22),
		gfx.MoveTo(2, 12), gfx.LineTo(4, 12),
		gfx.MoveTo(20, 12), gfx.LineTo(22, 12),
		gfx.MoveTo(4.93, 4.93), gfx.LineTo(6.34, 6.34),
		gfx.MoveTo(17.66, 17.66), gfx.LineTo(19.07, 19.07),
		gfx.MoveTo(19.07, 4.93), gfx.LineTo(17.66, 6.34),
		gfx.MoveTo(6.34, 17.66), gfx.LineTo(4.93, 19.07),
	},
}

var themeMoonIcon = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(20.5, 13.5),
		gfx.CubicTo(19.6, 17.8, 15.8, 21.0, 11.2, 21.0),
		gfx.CubicTo(6.1, 21.0, 2.0, 16.9, 2.0, 11.8),
		gfx.CubicTo(2.0, 7.2, 5.2, 3.4, 9.5, 2.5),
		gfx.CubicTo(8.3, 5.5, 8.9, 9.1, 11.4, 11.6),
		gfx.CubicTo(13.9, 14.1, 17.5, 14.7, 20.5, 13.5),
		gfx.ClosePath(),
	},
}

func (m *Model) renderHeaderBadges() {
	if m.monitorStopping.Load() {
		ui.Badge("正在停止...").Secondary()
	} else if m.deps.Manager != nil && m.deps.Manager.Running() {
		ui.Badge("监控运行中").Success()
	} else {
		ui.Badge("监控已停止").Secondary()
	}

	if m.deps.Pipeline != nil && m.deps.Pipeline.QR() != nil && m.deps.Pipeline.QR().Available() {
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
