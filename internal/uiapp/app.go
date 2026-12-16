package uiapp

import (
	"context"
	"fmt"

	"github.com/vivaui/viva/ui"

	"micros-scan/internal/config"
	"micros-scan/internal/logging"
	"micros-scan/internal/recognizer"
	"micros-scan/internal/recognizer/barcode"
	"micros-scan/internal/service"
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
	OnConfigChange func(cfg *config.Config)
	OnInvalidate   func()
}

// Model holds all UI state for Micros Scan.
type Model struct {
	deps Deps

	activeTab Tab

	bannerText  string
	bannerIsErr bool
	dialogBusy  bool

	debug    debugState
	settings settingsForm
	logs     logsState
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
	if d.LogBuffer == nil {
		d.LogBuffer = logging.NewRingBuffer(200)
	}
	if d.Pipeline == nil {
		bar := barcode.NewRecognizer(d.Config.Barcode.Formats, d.Config.Barcode.TryHarder, nil)
		d.Pipeline = recognizer.NewPipeline(nil, bar, d.Config, nil)
	}

	m := &Model{
		deps:      d,
		activeTab: TabDashboard,
		debug: debugState{
			mode:       debugModePipeline,
			cropWidth:  600,
			cropHeight: 650,
		},
		logs: logsState{
			levelFilter: "ALL",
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

// Page renders the root Micros Scan UI on every Viva paint pass.
func (m *Model) Page() {
	if m.deps.OnInvalidate == nil {
		if inv := ui.CurrentPage().GetInvalidator(); inv != nil {
			m.deps.OnInvalidate = inv.Invalidate
		}
	}
	theme := ui.PageTheme()
	tabs := []Tab{TabDashboard, TabDebug, TabSettings, TabLogs}
	tabLabel := func(t Tab) string {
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

	ui.Column().Fill().Pad(16).Gap(12).Children(func() {
		// Top header with title, status badges, and navigation tabs.
		ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
			ui.Column().Gap(2).Children(func() {
				ui.Text("Micros Scan").FontSize(20).Bold()
				ui.Text(fmt.Sprintf("配置文件: %s", m.deps.ConfigPath)).FontSize(11).Muted()
			})
			ui.Spacer()
			m.renderHeaderBadges()
		})

		ui.Tabs(&m.activeTab, tabs, tabLabel)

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

		ui.Scroll().Fill().Children(func() {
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
}

func (m *Model) renderHeaderBadges() {
	if m.deps.Manager != nil && m.deps.Manager.Running() {
		ui.Badge("监控运行中").Success()
	} else {
		ui.Badge("监控已停止").Secondary()
	}

	if m.deps.Pipeline != nil && m.deps.Pipeline.QR() != nil && m.deps.Pipeline.QR().Available() {
		ui.Badge("WeChatQRCode 就绪").Primary()
	} else {
		ui.Badge("WeChatQRCode 降级").Danger()
	}

	if m.deps.HTTP != nil && m.deps.HTTP.Running() {
		ui.Badge("HTTP 调试开启").Primary()
	} else {
		ui.Badge("HTTP 调试关闭").Secondary()
	}
}
