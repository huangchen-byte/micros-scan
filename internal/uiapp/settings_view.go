package uiapp

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/inputnumber"

	"micros-scan/internal/config"
	"micros-scan/internal/recognizer/barcode"
)

type settingsCategory uint8

const (
	settingsCatListen settingsCategory = iota
	settingsCatWorker
	settingsCatHTTP
	settingsCatDesktop
)

type settingsForm struct {
	activeCategory     settingsCategory
	searchQuery        string
	advancedListenOpen bool

	uploadHost          string
	uploadPort          string
	uploadPath          string
	remoteSavePath      string
	readPath            string
	backPath            string
	pollIntervalMS      float64
	scanExistingOnStart bool
	stableCheckDelayMS  float64
	stableCheckRetries  float64
	uploadRetryCount    float64
	connectTimeoutMS    float64
	readTimeoutMS       float64
	allowedExtensions   string

	qr      config.QRCodeConfig
	barcode config.BarcodeConfig

	concurrency     float64
	queueSize       float64
	shutdownWaitSec float64

	httpEnabled     bool
	httpHost        string
	httpPort        float64
	httpContextPath string
	httpMaxFileMB   float64

	autoStart      bool
	startMinimized bool
	minimizeToTray bool
	darkMode       bool

	logDir        string
	logLevel      string
	logMaxSizeMB  float64
	logMaxAgeDays float64

	// Retained Viva inputnumber controls (must not be copied after first paint).
	numPollIntervalMS     *inputnumber.InputNumber
	numUploadRetryCount   *inputnumber.InputNumber
	numConnectTimeoutMS   *inputnumber.InputNumber
	numReadTimeoutMS      *inputnumber.InputNumber
	numStableCheckDelayMS *inputnumber.InputNumber
	numStableCheckRetries *inputnumber.InputNumber
	numConcurrency        *inputnumber.InputNumber
	numQueueSize          *inputnumber.InputNumber
	numShutdownWaitSec    *inputnumber.InputNumber
	numHTTPPort           *inputnumber.InputNumber
	numHTTPMaxFileMB      *inputnumber.InputNumber
	numLogMaxSizeMB       *inputnumber.InputNumber
	numLogMaxAgeDays      *inputnumber.InputNumber
}

func newIntStepper(label string, minVal, maxVal, step float64) *inputnumber.InputNumber {
	return inputnumber.New().
		Min(minVal).
		Max(maxVal).
		Step(step).
		Precision(0).
		ButtonLabels("减少"+label, "增加"+label)
}

func (f *settingsForm) initControls() {
	if f.numPollIntervalMS != nil {
		return
	}
	f.numPollIntervalMS = newIntStepper("轮询间隔", 100, 600000, 500)
	f.numUploadRetryCount = newIntStepper("上传重试次数", 0, 20, 1)
	f.numConnectTimeoutMS = newIntStepper("连接超时", 100, 60000, 500)
	f.numReadTimeoutMS = newIntStepper("读取超时", 500, 120000, 500)
	f.numStableCheckDelayMS = newIntStepper("稳定检测间隔", 0, 10000, 100)
	f.numStableCheckRetries = newIntStepper("稳定检测次数", 0, 100, 1)
	f.numConcurrency = newIntStepper("并发 Worker 数", 1, 64, 1)
	f.numQueueSize = newIntStepper("队列容量", 10, 10000, 50)
	f.numShutdownWaitSec = newIntStepper("停机等待", 0, 300, 5)
	f.numHTTPPort = newIntStepper("监听端口", 1, 65535, 1)
	f.numHTTPMaxFileMB = newIntStepper("单图上限", 1, 200, 1)
	f.numLogMaxSizeMB = newIntStepper("单文件上限", 1, 2048, 10)
	f.numLogMaxAgeDays = newIntStepper("日志保留天数", 0, 3650, 5)
}

func (f *settingsForm) loadFromConfig(c *config.Config) {
	cp := c.Clone()
	_ = cp.Listen.SyncUploadFields()

	f.uploadHost = cp.Listen.UploadHost
	if cp.Listen.UploadPort > 0 {
		f.uploadPort = strconv.Itoa(cp.Listen.UploadPort)
	} else {
		f.uploadPort = ""
	}
	f.uploadPath = cp.Listen.UploadPath
	f.remoteSavePath = cp.Listen.RemoteSavePath
	f.readPath = cp.Listen.ReadPath
	f.backPath = cp.Listen.BackPath
	f.pollIntervalMS = float64(cp.Listen.PollIntervalMS)
	f.scanExistingOnStart = cp.Listen.ScanExistingOnStart
	f.stableCheckDelayMS = float64(cp.Listen.StableCheckDelayMS)
	f.stableCheckRetries = float64(cp.Listen.StableCheckRetries)
	f.uploadRetryCount = float64(cp.Listen.UploadRetryCount)
	f.connectTimeoutMS = float64(cp.Listen.ConnectTimeoutMS)
	f.readTimeoutMS = float64(cp.Listen.ReadTimeoutMS)
	f.allowedExtensions = strings.Join(cp.Listen.AllowedExtensions, ", ")

	f.qr = cp.QRCode
	f.barcode = cp.Barcode

	f.concurrency = float64(cp.Worker.Concurrency)
	f.queueSize = float64(cp.Worker.QueueSize)
	f.shutdownWaitSec = float64(cp.Worker.ShutdownWaitSec)

	f.httpEnabled = cp.HTTP.Enabled
	f.httpHost = cp.HTTP.Host
	f.httpPort = float64(cp.HTTP.Port)
	f.httpContextPath = cp.HTTP.ContextPath
	f.httpMaxFileMB = float64(cp.HTTP.MaxFileMB)

	f.autoStart = cp.App.AutoStart
	f.startMinimized = cp.App.StartMinimized
	f.minimizeToTray = cp.App.MinimizeToTray
	f.darkMode = cp.App.DarkMode

	f.logDir = cp.Logging.Dir
	f.logLevel = cp.Logging.Level
	f.logMaxSizeMB = float64(cp.Logging.MaxSizeMB)
	f.logMaxAgeDays = float64(cp.Logging.MaxAgeDays)
}

func (f *settingsForm) toConfig() (*config.Config, error) {
	next := config.Default()
	next.Listen.UploadURL = ""
	next.Listen.UploadHost = strings.TrimSpace(f.uploadHost)
	if rawPort := strings.TrimSpace(f.uploadPort); rawPort != "" {
		port, perr := strconv.Atoi(rawPort)
		if perr != nil {
			return nil, fmt.Errorf("远程上传端口必须是整数: %q", rawPort)
		}
		if port < 1 || port > 65535 {
			return nil, fmt.Errorf("远程上传端口必须在 1-65535 之间，当前为 %d", port)
		}
		next.Listen.UploadPort = port
	} else {
		next.Listen.UploadPort = 0
	}
	next.Listen.UploadPath = strings.TrimSpace(f.uploadPath)
	next.Listen.RemoteSavePath = strings.TrimSpace(f.remoteSavePath)
	next.Listen.ReadPath = strings.TrimSpace(f.readPath)
	next.Listen.BackPath = strings.TrimSpace(f.backPath)
	next.Listen.ScanExistingOnStart = f.scanExistingOnStart

	next.Listen.PollIntervalMS = int(math.Round(f.pollIntervalMS))
	next.Listen.StableCheckDelayMS = int(math.Round(f.stableCheckDelayMS))
	next.Listen.StableCheckRetries = int(math.Round(f.stableCheckRetries))
	next.Listen.UploadRetryCount = int(math.Round(f.uploadRetryCount))
	next.Listen.ConnectTimeoutMS = int(math.Round(f.connectTimeoutMS))
	next.Listen.ReadTimeoutMS = int(math.Round(f.readTimeoutMS))
	next.Listen.AllowedExtensions = splitCSV(f.allowedExtensions)

	next.QRCode = f.qr
	next.Barcode = f.barcode
	next.Barcode.Formats = append([]string(nil), f.barcode.Formats...)

	next.Worker.Concurrency = int(math.Round(f.concurrency))
	next.Worker.QueueSize = int(math.Round(f.queueSize))
	next.Worker.ShutdownWaitSec = int(math.Round(f.shutdownWaitSec))

	next.HTTP.Enabled = f.httpEnabled
	next.HTTP.Host = strings.TrimSpace(f.httpHost)
	next.HTTP.ContextPath = strings.TrimSpace(f.httpContextPath)
	next.HTTP.Port = int(math.Round(f.httpPort))
	next.HTTP.MaxFileMB = int(math.Round(f.httpMaxFileMB))

	next.App.AutoStart = f.autoStart
	next.App.StartMinimized = f.startMinimized
	next.App.MinimizeToTray = f.minimizeToTray
	next.App.DarkMode = f.darkMode

	next.Logging.Dir = strings.TrimSpace(f.logDir)
	next.Logging.Level = strings.TrimSpace(f.logLevel)
	next.Logging.MaxSizeMB = int(math.Round(f.logMaxSizeMB))
	next.Logging.MaxAgeDays = int(math.Round(f.logMaxAgeDays))

	if err := next.Validate(); err != nil {
		return nil, err
	}
	return next, nil
}

func (f *settingsForm) uploadURLPreview() string {
	u, err := f.buildCurrentUploadURL()
	if err != nil {
		return "地址格式异常: " + err.Error()
	}
	if u != "" {
		return "当前拼接地址: " + u + "（仅 HTTP 200 视为成功）"
	}
	return "请填写 IP / 主机、端口与路径，自动拼接为 http(s)://IP:端口/路径（仅 HTTP 200 视为成功）"
}

func (f *settingsForm) buildCurrentUploadURL() (string, error) {
	port := 0
	if rawPort := strings.TrimSpace(f.uploadPort); rawPort != "" {
		v, err := strconv.Atoi(rawPort)
		if err != nil {
			return "", fmt.Errorf("端口格式错误: %q（需为 1-65535 的整数）", rawPort)
		}
		if v < 1 || v > 65535 {
			return "", fmt.Errorf("端口超出范围: %d（需在 1-65535 之间）", v)
		}
		port = v
	}
	return config.BuildUploadURL(f.uploadHost, port, f.uploadPath)
}

func (m *Model) resetUploadTestState() {
	m.uploadTest.mu.Lock()
	m.uploadTest.seq++
	m.uploadTest.busy = false
	m.uploadTest.hasRes = false
	m.uploadTest.ok = false
	m.uploadTest.message = ""
	m.uploadTest.mu.Unlock()
}

func (m *Model) snapshotUploadTestState() (busy, hasRes, ok bool, message string) {
	m.uploadTest.mu.Lock()
	defer m.uploadTest.mu.Unlock()
	return m.uploadTest.busy, m.uploadTest.hasRes, m.uploadTest.ok, m.uploadTest.message
}

func (m *Model) triggerUploadURLTest() {
	targetURL, err := m.settings.buildCurrentUploadURL()
	if err != nil {
		m.uploadTest.mu.Lock()
		m.uploadTest.seq++
		m.uploadTest.busy = false
		m.uploadTest.hasRes = true
		m.uploadTest.ok = false
		m.uploadTest.message = err.Error()
		m.uploadTest.mu.Unlock()
		return
	}
	if strings.TrimSpace(targetURL) == "" {
		m.uploadTest.mu.Lock()
		m.uploadTest.seq++
		m.uploadTest.busy = false
		m.uploadTest.hasRes = true
		m.uploadTest.ok = false
		m.uploadTest.message = "请先填写远程上传 IP / 主机"
		m.uploadTest.mu.Unlock()
		return
	}

	m.uploadTest.mu.Lock()
	if m.uploadTest.busy {
		m.uploadTest.mu.Unlock()
		return
	}
	m.uploadTest.seq++
	seq := m.uploadTest.seq
	m.uploadTest.busy = true
	m.uploadTest.hasRes = true
	m.uploadTest.ok = false
	m.uploadTest.message = "正在测试连接..."
	m.uploadTest.mu.Unlock()

	connTimeout := time.Duration(int(math.Round(m.settings.connectTimeoutMS))) * time.Millisecond
	readTimeout := time.Duration(int(math.Round(m.settings.readTimeoutMS))) * time.Millisecond
	if connTimeout <= 0 {
		connTimeout = time.Second
	}
	if readTimeout <= 0 {
		readTimeout = 5 * time.Second
	}
	tester := m.deps.TestUploadURL
	invalidate := m.deps.OnInvalidate

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), connTimeout+readTimeout+time.Second)
		defer cancel()

		res, testErr := tester(ctx, targetURL, connTimeout, readTimeout)

		m.uploadTest.mu.Lock()
		if m.uploadTest.seq == seq {
			m.uploadTest.busy = false
			m.uploadTest.hasRes = true
			if testErr != nil {
				m.uploadTest.ok = false
				m.uploadTest.message = testErr.Error()
			} else {
				m.uploadTest.ok = true
				m.uploadTest.message = res.Message
			}
		}
		m.uploadTest.mu.Unlock()

		if invalidate != nil {
			invalidate()
		}
	}()
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (m *Model) pickDirectoryAfterPaint(title string, target *string, errPrefix string) {
	if m.dialogBusy {
		return
	}
	initial := *target
	ui.After(func() {
		if m.dialogBusy {
			return
		}
		m.dialogBusy = true
		defer func() { m.dialogBusy = false }()

		dir, err := m.deps.Platform.PickDirectory(title, initial)
		if err != nil {
			if err != app.ErrCanceled {
				m.setBanner(errPrefix+": "+err.Error(), true)
			}
			return
		}
		if strings.TrimSpace(dir) != "" {
			*target = dir
			m.saveSettings(false)
		}
	})
}

type settingSearchItem struct {
	keywords string
	render   func()
}

func (m *Model) renderSettingsView() {
	m.settings.initControls()
	logLevels := []string{"debug", "info", "warn", "error"}
	changed := false

	// Reusable row renderers shared across category views and cross-category search.
	rowReadPath := func() {
		settingPathRow(
			settingRowMeta{
				Title:    "监听目录",
				Tooltip:  "扫描仪落盘图片的监控目录（listen.read_path），默认在程序同级目录新建 scanImg。",
				Required: true,
			},
			m.settings.readPath,
			settingPathOptions{
				ButtonText:     "选择",
				EmptyText:      "未设置（默认 scanImg）",
				Disabled:       m.dialogBusy,
				HighlightEmpty: true,
				OnPick: func() {
					m.pickDirectoryAfterPaint("选择监听目录", &m.settings.readPath, "选择监听目录失败")
				},
			},
		)
	}
	rowBackPath := func() {
		settingPathRow(
			settingRowMeta{
				Title:   "备份目录",
				Tooltip: "处理后按结果加前缀归档（upload_success_ / upload_failed_ / error_）；留空则直接删除原文件。",
			},
			m.settings.backPath,
			settingPathOptions{
				ButtonText: "选择",
				EmptyText:  "未设置（直接删除原文件）",
				Disabled:   m.dialogBusy,
				AllowClear: true,
				OnPick: func() {
					m.pickDirectoryAfterPaint("选择备份目录", &m.settings.backPath, "选择备份目录失败")
				},
				OnClear: func() {
					m.settings.backPath = ""
					changed = true
				},
			},
		)
	}
	rowUploadAddr := func() {
		settingBlockRow(
			settingRowMeta{
				Title:       "远程上传地址",
				Description: m.settings.uploadURLPreview(),
				Required:    true,
			},
			func() {
				ui.Column().FillWidth().Gap(8).Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
						ui.Row().Grow(2).Basis(0).Items(ui.Center).Gap(6).Children(func() {
							ui.Text("IP").FontSize(12).Muted()
							hostWrap := ui.Row().Grow(1).Basis(0)
							if strings.TrimSpace(m.settings.uploadHost) == "" {
								hostWrap = hostWrap.Border(1.5, ui.PageTheme().Danger).Radius(ui.PageTheme().Metrics.RadiusControl)
							}
							hostWrap.Children(func() {
								if ui.TextField(&m.settings.uploadHost, "远程上传 IP", "例如 192.168.21.21 或 https://example.com").Grow(1).Changed() {
									changed = true
									m.resetUploadTestState()
								}
							})
						})
						ui.Row().Width(136).Items(ui.Center).Gap(6).Children(func() {
							ui.Text("端口").FontSize(12).Muted()
							if ui.TextField(&m.settings.uploadPort, "远程上传端口", strconv.Itoa(config.DefaultUploadPort)).Grow(1).Changed() {
								changed = true
								m.resetUploadTestState()
							}
						})
						ui.Row().Grow(3).Basis(0).Items(ui.Center).Gap(6).Children(func() {
							ui.Text("路径").FontSize(12).Muted()
							if ui.TextField(&m.settings.uploadPath, "远程上传路径", config.DefaultUploadPath).Grow(1).Changed() {
								changed = true
								m.resetUploadTestState()
							}
						})
						testBusy, _, _, _ := m.snapshotUploadTestState()
						btnLabel := "测试"
						if testBusy {
							btnLabel = "测试中..."
						}
						if ui.Button(btnLabel).Outline().Disabled(testBusy).Shrink(0).Clicked() {
							m.triggerUploadURLTest()
						}
					})
					testBusy, testHasRes, testOK, testMsg := m.snapshotUploadTestState()
					if testHasRes && testMsg != "" {
						statusColor := ui.PageTheme().MutedForeground
						if !testBusy {
							if testOK {
								statusColor = ui.PageTheme().Success
							} else {
								statusColor = ui.PageTheme().Danger
							}
						}
						ui.Wrap(testMsg).FontSize(settingDescFontSize).Color(statusColor)
					}
				})
			},
		)
	}
	rowRemoteSavePath := func() {
		settingInfoRow(
			settingRowMeta{
				Title:       "服务器存储路径",
				Description: "上传请求体中的 uploadPath 字段，默认界面只读展示。",
			},
			m.settings.remoteSavePath,
			config.DefaultRemoteSavePath,
		)
	}
	rowPollInterval := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "轮询间隔 (ms)",
				Description: "目录扫描周期，范围 100 至 600000 ms，默认 1000 ms。",
			},
			m.settings.numPollIntervalMS,
			&m.settings.pollIntervalMS,
		) {
			changed = true
		}
	}
	rowUploadRetry := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "上传重试次数",
				Description: "非 HTTP 200 或网络异常时指数退避重试次数，范围 0 至 20，默认 3。",
			},
			m.settings.numUploadRetryCount,
			&m.settings.uploadRetryCount,
		) {
			changed = true
		}
	}
	rowConnectTimeout := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "连接超时 (ms)",
				Description: "建立 HTTP 连接超时时间，范围 100 至 60000 ms，默认 1000 ms。",
			},
			m.settings.numConnectTimeoutMS,
			&m.settings.connectTimeoutMS,
		) {
			changed = true
		}
	}
	rowReadTimeout := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "读取超时 (ms)",
				Description: "等待服务端响应超时时间，范围 500 至 120000 ms，默认 5000 ms。",
			},
			m.settings.numReadTimeoutMS,
			&m.settings.readTimeoutMS,
		) {
			changed = true
		}
	}
	rowStableDelay := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "稳定检测间隔 (ms)",
				Description: "检测扫描仪是否写完文件的间隔，范围 0 至 10000 ms，默认 300 ms。",
			},
			m.settings.numStableCheckDelayMS,
			&m.settings.stableCheckDelayMS,
		) {
			changed = true
		}
	}
	rowStableRetries := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "稳定检测次数",
				Description: "连续两次文件大小与修改时间一致即判定稳定，范围 0 至 100，默认 10。",
			},
			m.settings.numStableCheckRetries,
			&m.settings.stableCheckRetries,
		) {
			changed = true
		}
	}
	rowAllowedExt := func() {
		display := strings.TrimSpace(m.settings.allowedExtensions)
		if display == "" {
			display = ".jpg"
		}
		settingRow(
			settingRowMeta{
				Title:       "允许扩展名",
				Description: "逗号分隔的监控文件后缀白名单，默认 .jpg，自动忽略 .tmp / .part 等临时文件。",
			},
			func() {
				ui.Wrap(display).
					FontSize(settingDescFontSize + 1).
					Muted().
					MaxWidth(300).
					TextEnd()
				if ui.Button("修改").Outline().Small().Clicked() {
					m.allowedExtDraft = m.settings.allowedExtensions
					m.allowedExtModalOpen = true
				}
			},
		)
	}
	rowScanExisting := func() {
		if settingSwitchRow(
			settingRowMeta{
				Title:       "启动监控时扫描存量图片",
				Description: "开启后会处理目录内已存在的历史图片；关闭时仅处理启动后新落盘的文件。",
			},
			&m.settings.scanExistingOnStart,
		) {
			changed = true
		}
	}
	rowConcurrency := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "并发 Worker 数",
				Description: "同时处理的图片数，建议不超过 CPU 核数，范围 1 至 64，默认 2。",
			},
			m.settings.numConcurrency,
			&m.settings.concurrency,
		) {
			changed = true
		}
	}
	rowQueueSize := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "队列容量",
				Description: "待处理任务缓冲队列上限，范围 10 至 10000，默认 200。",
			},
			m.settings.numQueueSize,
			&m.settings.queueSize,
		) {
			changed = true
		}
	}
	rowShutdownWait := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "停机等待 (秒)",
				Description: "停止监控时等待在途任务排空的最长时间，范围 0 至 300 秒，默认 30 秒。",
			},
			m.settings.numShutdownWaitSec,
			&m.settings.shutdownWaitSec,
		) {
			changed = true
		}
	}
	rowHTTPEnabled := func() {
		if settingSwitchRow(
			settingRowMeta{
				Title:       "启动时自动开启本地 HTTP 调试服务",
				Description: "开启后暴露兼容原 ScanController 的 /scan/qrcode/* 内存调试接口。",
			},
			&m.settings.httpEnabled,
		) {
			changed = true
		}
	}
	rowHTTPHost := func() {
		if settingTextRow(
			settingRowMeta{
				Title:       "监听地址",
				Description: "本地调试服务绑定地址，默认 127.0.0.1 仅允许本机访问。",
			},
			&m.settings.httpHost,
			"127.0.0.1",
			220,
		) {
			changed = true
		}
	}
	rowHTTPPort := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "监听端口",
				Description: "本地 HTTP 调试服务端口，范围 1 至 65535，默认 51706。",
			},
			m.settings.numHTTPPort,
			&m.settings.httpPort,
		) {
			changed = true
		}
	}
	rowHTTPContextPath := func() {
		if settingTextRow(
			settingRowMeta{
				Title:       "上下文路径",
				Description: "调试接口根路径前缀，默认 /scan-config。",
			},
			&m.settings.httpContextPath,
			"/scan-config",
			220,
		) {
			changed = true
		}
	}
	rowHTTPMaxFileMB := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "单图上限 (MB)",
				Description: "调试接口单次上传图片大小限制，范围 1 至 200 MB，默认 10 MB。",
			},
			m.settings.numHTTPMaxFileMB,
			&m.settings.httpMaxFileMB,
		) {
			changed = true
		}
	}
	rowAutoStart := func() {
		if settingSwitchRow(
			settingRowMeta{
				Title:       "开机自动启动",
				Description: "登录操作系统时自动启动 Micros Scan。",
			},
			&m.settings.autoStart,
		) {
			changed = true
		}
	}
	rowStartMinimized := func() {
		if settingSwitchRow(
			settingRowMeta{
				Title:       "开机启动时最小化到托盘",
				Description: "开机自启拉起时隐藏主窗口至系统托盘，若托盘不可用则自动显示主窗口。",
			},
			&m.settings.startMinimized,
		) {
			changed = true
		}
	}
	rowMinimizeToTray := func() {
		if settingSwitchRow(
			settingRowMeta{
				Title:       "关闭窗口时最小化到系统托盘",
				Description: "点击关闭按钮隐藏至托盘继续后台监控，右键托盘菜单可彻底退出程序。",
			},
			&m.settings.minimizeToTray,
		) {
			changed = true
		}
	}
	rowLogDir := func() {
		settingPathRow(
			settingRowMeta{
				Title:       "日志目录",
				Description: "按天与单文件上限自动滚动写入 micros-scan-info.log 与 micros-scan-error.log，默认在程序同级 config\\log。",
			},
			m.settings.logDir,
			settingPathOptions{
				ButtonText: "选择",
				EmptyText:  "未设置（默认 config\\log）",
				Disabled:   m.dialogBusy,
				OnPick: func() {
					m.pickDirectoryAfterPaint("选择日志目录", &m.settings.logDir, "选择日志目录失败")
				},
			},
		)
	}
	rowLogLevel := func() {
		if settingChoiceRow(
			settingRowMeta{
				Title:       "日志级别",
				Description: "控制落盘及实时日志视图输出的最低级别，默认 INFO。",
			},
			&m.settings.logLevel,
			logLevels,
			func(v string) string { return strings.ToUpper(v) },
		) {
			changed = true
		}
	}
	rowLogMaxSize := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "单文件上限 (MB)",
				Description: "单个日志文件超过上限后自动切片归档，范围 1 至 2048 MB，默认 100 MB。",
			},
			m.settings.numLogMaxSizeMB,
			&m.settings.logMaxSizeMB,
		) {
			changed = true
		}
	}
	rowLogMaxAge := func() {
		if settingNumberRow(
			settingRowMeta{
				Title:       "日志保留天数",
				Description: "超期归档日志自动清理，0 表示不自动清理，范围 0 至 3650 天，默认 30 天。",
			},
			m.settings.numLogMaxAgeDays,
			&m.settings.logMaxAgeDays,
		) {
			changed = true
		}
	}

	searchCatalog := []settingSearchItem{
		{keywords: "监听目录 scanImg read_path 路径 扫描", render: rowReadPath},
		{keywords: "备份目录 归档 删除 back_path 路径", render: rowBackPath},
		{keywords: "远程上传地址 IP 端口 路径 url http upload", render: rowUploadAddr},
		{keywords: "服务器存储路径 uploadPath remote_save_path 远程 目录", render: rowRemoteSavePath},
		{keywords: "轮询间隔 ms 扫描周期 poll", render: rowPollInterval},
		{keywords: "上传重试次数 退避 重试 retry", render: rowUploadRetry},
		{keywords: "连接超时 ms http 超时 connect timeout", render: rowConnectTimeout},
		{keywords: "读取超时 ms 响应 超时 read timeout", render: rowReadTimeout},
		{keywords: "稳定检测间隔 ms 写完 文件 stable delay", render: rowStableDelay},
		{keywords: "稳定检测次数 连续 文件 stable retries", render: rowStableRetries},
		{keywords: "允许扩展名 后缀 jpg png bmp tif 白名单 ext", render: rowAllowedExt},
		{keywords: "启动监控时扫描存量图片 历史 存量 scan existing", render: rowScanExisting},
		{keywords: "并发 Worker 数 线程 CPU concurrency", render: rowConcurrency},
		{keywords: "队列容量 缓冲 任务 queue", render: rowQueueSize},
		{keywords: "停机等待 秒 排空 优雅关闭 shutdown", render: rowShutdownWait},
		{keywords: "启动时自动开启本地 HTTP 调试服务 ScanController 开关 http", render: rowHTTPEnabled},
		{keywords: "监听地址 127.0.0.1 host http 调试", render: rowHTTPHost},
		{keywords: "监听端口 51706 port http 调试", render: rowHTTPPort},
		{keywords: "上下文路径 scan-config 前缀 context http", render: rowHTTPContextPath},
		{keywords: "单图上限 MB 大小 限制 http", render: rowHTTPMaxFileMB},
		{keywords: "开机自动启动 开机自启 自启动 登录 启动 autostart startup", render: rowAutoStart},
		{keywords: "关闭窗口时最小化到系统托盘 托盘 后台 tray", render: rowMinimizeToTray},
		{keywords: "日志目录 log 路径 dir", render: rowLogDir},
		{keywords: "日志级别 DEBUG INFO WARN ERROR level", render: rowLogLevel},
		{keywords: "单文件上限 MB 日志 切片 max size", render: rowLogMaxSize},
		{keywords: "日志保留天数 清理 天 age", render: rowLogMaxAge},
	}
	if m.settings.autoStart {
		searchCatalog = append(searchCatalog, settingSearchItem{
			keywords: "开机启动时最小化到托盘 静默启动 托盘 隐藏 minimized autostart",
			render:   rowStartMinimized,
		})
	}

	theme := ui.PageTheme()
	rim := theme.Foreground
	rim.Alpha *= 0.12
	hoverBg := theme.Foreground
	hoverBg.Alpha = 0.05

	type navEntry struct {
		cat      settingsCategory
		title    string
		subtitle string
		dotColor *gfx.Color
	}
	coreReady := strings.TrimSpace(m.settings.readPath) != "" && strings.TrimSpace(m.settings.uploadHost) != ""
	listenDot := theme.Danger
	if coreReady {
		listenDot = theme.Success
	}
	httpSub := "已关闭"
	var httpDot *gfx.Color
	if m.settings.httpEnabled {
		httpSub = fmt.Sprintf("已开启 :%d", int(math.Round(m.settings.httpPort)))
		c := theme.Primary
		httpDot = &c
	}
	navEntries := []navEntry{
		{
			cat:      settingsCatListen,
			title:    "监听与上传",
			subtitle: "核心目录与远程接口",
			dotColor: &listenDot,
		},
		{
			cat:      settingsCatWorker,
			title:    "性能与模型",
			subtitle: fmt.Sprintf("%d Worker · 队列 %d", int(math.Round(m.settings.concurrency)), int(math.Round(m.settings.queueSize))),
		},
		{
			cat:      settingsCatHTTP,
			title:    "HTTP 调试服务",
			subtitle: httpSub,
			dotColor: httpDot,
		},
		{
			cat:      settingsCatDesktop,
			title:    "桌面与日志",
			subtitle: fmt.Sprintf("%s · 保留 %d 天", strings.ToUpper(m.settings.logLevel), int(math.Round(m.settings.logMaxAgeDays))),
		},
	}

	trimmedQuery := strings.ToLower(strings.TrimSpace(m.settings.searchQuery))

	ui.Row().Fill().Gap(16).Children(func() {
		// Left sidebar: search box, category navigation, and reset action.
		ui.Column().
			Width(212).
			Shrink(0).
			Background(theme.Card).
			Border(1, rim).
			Radius(theme.Metrics.RadiusSurface + 2).
			Pad(12).
			Gap(10).
			Children(func() {
				ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.TextField(&m.settings.searchQuery, "搜索配置项", "搜索配置项...").Grow(1)
					trimmedQuery = strings.ToLower(strings.TrimSpace(m.settings.searchQuery))
					if trimmedQuery != "" {
						if ui.Button("清除").Ghost().Small().Clicked() {
							m.settings.searchQuery = ""
							trimmedQuery = ""
						}
					}
				})

				ui.Column().FillWidth().Gap(4).Children(func() {
					for _, item := range navEntries {
						active := trimmedQuery == "" && m.settings.activeCategory == item.cat
						btn := ui.ButtonBase(item.title).
							FillWidth().
							PadX(10).
							PadY(8).
							Radius(theme.Metrics.RadiusControl)
						if active {
							btn = btn.Background(theme.Muted).Border(1, rim)
						} else {
							btn = btn.Hover(ui.Look{}.Background(hoverBg))
						}
						if btn.Children(func() {
							ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
								ui.Column().Grow(1).Basis(0).Gap(2).Children(func() {
									titleTxt := ui.Text(item.title).FontSize(13)
									if active {
										titleTxt.Weight(gfx.WeightSemibold)
									}
									ui.Text(item.subtitle).FontSize(11).Muted()
								})
								if item.dotColor != nil {
									ui.Container().Width(7).Height(7).Radius(4).Background(*item.dotColor).Shrink(0)
								}
							})
						}).Clicked() {
							m.settings.activeCategory = item.cat
							m.settings.searchQuery = ""
							trimmedQuery = ""
						}
					}
				})

				ui.Spacer()
				ui.Divider()

				if ui.Button("恢复默认参数").Secondary().FillWidth().Clicked() {
					m.settings.loadFromConfig(config.Default())
					m.resetUploadTestState()
					m.saveSettings(true)
				}
				ui.Wrap("修改自动保存 | 带 * 为启动监控必填项").FontSize(11).Muted()
			})

		// Right detail pane: independently scrollable active category or search results.
		ui.Column().Grow(1).Basis(0).Children(func() {
			ui.Scroll().Fill().Children(func() {
				ui.Column().FillWidth().Gap(settingSectionGap).PadRight(4).Children(func() {
					if trimmedQuery != "" {
						matched := make([]func(), 0, len(searchCatalog))
						for _, item := range searchCatalog {
							if strings.Contains(strings.ToLower(item.keywords), trimmedQuery) {
								matched = append(matched, item.render)
							}
						}
						if len(matched) == 0 {
							settingSection(
								"搜索结果 (0 项)",
								"未找到匹配的配置项，请尝试其他关键词或清除搜索框。",
								func() {
									ui.Row().FillWidth().PadX(settingRowPadX).PadY(24).Children(func() {
										ui.Text("没有匹配「" + strings.TrimSpace(m.settings.searchQuery) + "」的配置项").FontSize(13).Muted()
									})
								},
							)
						} else {
							settingSection(
								fmt.Sprintf("搜索结果 (%d 项)", len(matched)),
								"已跨全部分组过滤匹配的配置项，修改后自动保存",
								matched...,
							)
						}
						return
					}

					switch m.settings.activeCategory {
					case settingsCatListen:
						settingSection(
							"目录监听与远程上传",
							"配置扫描仪落盘目录、结果归档目录及远程接收接口",
							rowReadPath,
							rowBackPath,
							rowUploadAddr,
							rowRemoteSavePath,
						)
						advSummary := fmt.Sprintf(
							"轮询 %dms · 重试 %d 次 · 超时 %d/%dms · 稳定 %dms×%d",
							int(math.Round(m.settings.pollIntervalMS)),
							int(math.Round(m.settings.uploadRetryCount)),
							int(math.Round(m.settings.connectTimeoutMS)),
							int(math.Round(m.settings.readTimeoutMS)),
							int(math.Round(m.settings.stableCheckDelayMS)),
							int(math.Round(m.settings.stableCheckRetries)),
						)
						settingCollapsibleSection(
							"高级参数：轮询、超时与文件稳定检测",
							"8 项",
							advSummary,
							&m.settings.advancedListenOpen,
							rowPollInterval,
							rowUploadRetry,
							rowConnectTimeout,
							rowReadTimeout,
							rowStableDelay,
							rowStableRetries,
							rowAllowedExt,
							rowScanExisting,
						)

					case settingsCatWorker:
						settingSection(
							"并发处理池",
							"控制 Worker 并发处理规模与停机排空时长",
							rowConcurrency,
							rowQueueSize,
							rowShutdownWait,
						)

					case settingsCatHTTP:
						settingSection(
							"本地 HTTP 调试服务",
							"开启后暴露兼容原 ScanController 的本地内存调试接口",
							rowHTTPEnabled,
						)
						if m.settings.httpEnabled {
							host := strings.TrimSpace(m.settings.httpHost)
							if host == "" {
								host = "127.0.0.1"
							}
							ctxPath := strings.TrimSpace(m.settings.httpContextPath)
							if ctxPath == "" {
								ctxPath = "/scan-config"
							}
							endpointPreview := fmt.Sprintf("当前接口前缀: http://%s:%d%s/scan/qrcode/*", host, int(math.Round(m.settings.httpPort)), ctxPath)
							settingSection(
								"服务监听与限额",
								endpointPreview,
								rowHTTPHost,
								rowHTTPPort,
								rowHTTPContextPath,
								rowHTTPMaxFileMB,
							)
						} else {
							host := strings.TrimSpace(m.settings.httpHost)
							if host == "" {
								host = "127.0.0.1"
							}
							ui.Row().
								FillWidth().
								PadX(settingRowPadX).
								PadY(settingRowPadY).
								Background(theme.Card).
								Border(1, rim).
								Radius(theme.Metrics.RadiusSurface + 2).
								Items(ui.Center).
								Gap(12).
								Children(func() {
									ui.Wrap("当前处于关闭状态，开启后可配置监听地址、端口、上下文路径与单图上限。").FontSize(settingDescFontSize).Muted().Grow(1).Basis(0)
									ui.Text(fmt.Sprintf("%s:%d", host, int(math.Round(m.settings.httpPort)))).FontSize(settingDescFontSize).Muted().Shrink(0)
								})
						}

					case settingsCatDesktop:
						desktopRows := []func(){rowAutoStart}
						if m.settings.autoStart {
							desktopRows = append(desktopRows, rowStartMinimized)
						}
						desktopRows = append(desktopRows, rowMinimizeToTray)
						settingSection(
							"桌面行为",
							"控制开机自启、窗口关闭与系统托盘驻留策略",
							desktopRows...,
						)
						settingSection(
							"日志滚动策略",
							"控制本地日志文件落盘路径、级别与自动清理周期",
							rowLogDir,
							rowLogLevel,
							rowLogMaxSize,
							rowLogMaxAge,
						)
					}
				})
			})
		})
	})

	if changed {
		m.saveSettings(false)
	}
}

func (m *Model) saveSettings(resetDefault bool) {
	next, err := m.settings.toConfig()
	if err != nil {
		m.setBanner("配置校验失败: "+err.Error(), true)
		return
	}
	prevCfg := m.deps.Config
	prevAutoStart := prevCfg != nil && prevCfg.App.AutoStart
	autoStartChanged := prevCfg == nil || next.App.AutoStart != prevAutoStart
	autoStartSynced := false
	if autoStartChanged && m.deps.SetAutoStart != nil {
		if err := m.deps.SetAutoStart(next.App.AutoStart); err != nil {
			if resetDefault && prevCfg != nil {
				m.settings.loadFromConfig(prevCfg)
			} else {
				m.settings.autoStart = prevAutoStart
			}
			m.setBanner("设置开机自动启动失败: "+err.Error(), true)
			return
		}
		autoStartSynced = true
	}
	if err := m.deps.SaveConfig(m.deps.ConfigPath, next); err != nil {
		if autoStartSynced {
			_ = m.deps.SetAutoStart(prevAutoStart)
			if resetDefault && prevCfg != nil {
				m.settings.loadFromConfig(prevCfg)
			} else {
				m.settings.autoStart = prevAutoStart
			}
		}
		m.setBanner("保存配置文件失败: "+err.Error(), true)
		return
	}

	m.deps.Config = next
	m.setDarkMode(next.App.DarkMode)
	if m.deps.OnConfigChange != nil {
		m.deps.OnConfigChange(next)
	}
	if m.deps.Pipeline != nil {
		bar := barcode.NewRecognizer(next.Barcode.Formats, next.Barcode.TryHarder, nil)
		m.deps.Pipeline.UpdateConfig(next, bar)
	}
	if m.deps.Manager != nil {
		m.deps.Manager.UpdateConfig(next)
		if m.deps.Manager.Running() && resetDefault {
			m.setBanner("已恢复默认参数并保存；监听目录或并发线程调整将在下次重启监控后生效", false)
			return
		}
	}
	if resetDefault {
		m.setBanner("已恢复默认参数并保存至 "+m.deps.ConfigPath, false)
		return
	}
	if m.bannerIsErr {
		m.setBanner("", false)
	}
}
