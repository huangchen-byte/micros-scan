package uiapp

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/inputnumber"

	"micros-scan/internal/config"
	"micros-scan/internal/recognizer/barcode"
)

type settingsForm struct {
	uploadHost          string
	uploadPort          string
	uploadPath          string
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

	autoStartMonitor bool
	minimizeToTray   bool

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

	f.autoStartMonitor = cp.App.AutoStartMonitor
	f.minimizeToTray = cp.App.MinimizeToTray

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

	next.App.AutoStartMonitor = f.autoStartMonitor
	next.App.MinimizeToTray = f.minimizeToTray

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
	port := 0
	if rawPort := strings.TrimSpace(f.uploadPort); rawPort != "" {
		v, err := strconv.Atoi(rawPort)
		if err != nil {
			return fmt.Sprintf("端口格式错误: %q（需为 1-65535 的整数）", rawPort)
		}
		if v < 1 || v > 65535 {
			return fmt.Sprintf("端口超出范围: %d（需在 1-65535 之间）", v)
		}
		port = v
	}
	u, err := config.BuildUploadURL(f.uploadHost, port, f.uploadPath)
	if err != nil {
		return "地址格式异常: " + err.Error()
	}
	if u != "" {
		return "当前拼接地址: " + u + "（仅 HTTP 200 视为成功）"
	}
	return "请填写 IP / 主机、端口与路径，自动拼接为 http(s)://IP:端口/路径（仅 HTTP 200 视为成功）"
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

func (m *Model) renderSettingsView() {
	m.settings.initControls()
	logLevels := []string{"debug", "info", "warn", "error"}
	changed := false

	ui.Column().FillWidth().Gap(settingSectionGap).Children(func() {
		// Top action bar: instant auto-save removes manual save/revert buttons; keep reset to defaults only.
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			if ui.Button("恢复默认参数").Secondary().Clicked() {
				m.settings.loadFromConfig(config.Default())
				m.saveSettings(true)
			}
			ui.Spacer()
			ui.Text("修改后自动保存 | 带 * 为启动监控必填项").FontSize(12).Muted()
		})

		// Section 1: Listen & Upload
		settingSection(
			"目录监听与远程上传",
			"配置扫描仪落盘目录、结果归档目录及远程接收接口",
			func() {
				settingPathRow(
					settingRowMeta{
						Title:       "监听目录",
						Description: "扫描仪落盘图片的监控目录（listen.read_path），默认在程序同级目录新建 scanImg。",
						Required:    true,
					},
					m.settings.readPath,
					settingPathOptions{
						ButtonText: "选择",
						EmptyText:  "未设置（默认 scanImg）",
						Disabled:   m.dialogBusy,
						OnPick: func() {
							m.pickDirectoryAfterPaint("选择监听目录", &m.settings.readPath, "选择监听目录失败")
						},
					},
				)
			},
			func() {
				settingPathRow(
					settingRowMeta{
						Title:       "备份目录",
						Description: "处理后按结果加前缀归档（upload_success_ / upload_failed_ / error_）；留空则直接删除原文件。",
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
			},
			func() {
				settingBlockRow(
					settingRowMeta{
						Title:       "远程上传地址",
						Description: m.settings.uploadURLPreview(),
						Required:    true,
					},
					func() {
						ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
							ui.Row().Grow(2).Basis(0).Items(ui.Center).Gap(6).Children(func() {
								ui.Text("IP").FontSize(12).Muted()
								if ui.TextField(&m.settings.uploadHost, "远程上传 IP", "例如 192.168.21.223 或 https://example.com").Grow(1).Changed() {
									changed = true
								}
							})
							ui.Row().Width(136).Items(ui.Center).Gap(6).Children(func() {
								ui.Text("端口").FontSize(12).Muted()
								if ui.TextField(&m.settings.uploadPort, "远程上传端口", "9099").Grow(1).Changed() {
									changed = true
								}
							})
							ui.Row().Grow(3).Basis(0).Items(ui.Center).Gap(6).Children(func() {
								ui.Text("路径").FontSize(12).Muted()
								if ui.TextField(&m.settings.uploadPath, "远程上传路径", "/api/micros-biz-file/eletricDoc/scanCode").Grow(1).Changed() {
									changed = true
								}
							})
						})
					},
				)
			},
			func() {
				if settingNumberRow(
					settingRowMeta{
						Title:       "轮询间隔 (ms)",
						Description: "目录扫描周期，范围 100 至 600000 ms，默认 5000 ms。",
					},
					m.settings.numPollIntervalMS,
					&m.settings.pollIntervalMS,
				) {
					changed = true
				}
			},
			func() {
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
			},
			func() {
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
			},
			func() {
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
			},
			func() {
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
			},
			func() {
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
			},
			func() {
				if settingTextRow(
					settingRowMeta{
						Title:       "允许扩展名",
						Description: "逗号分隔的监控文件后缀白名单，自动忽略 .tmp / .part 等临时文件。",
					},
					&m.settings.allowedExtensions,
					".png, .jpg, .jpeg, .bmp, .tif, .tiff",
					280,
				) {
					changed = true
				}
			},
			func() {
				if settingSwitchRow(
					settingRowMeta{
						Title:       "启动监控时扫描存量图片",
						Description: "开启后会处理目录内已存在的历史图片；关闭时仅处理启动后新落盘的文件。",
					},
					&m.settings.scanExistingOnStart,
				) {
					changed = true
				}
			},
		)

		// Section 2: Worker Pool & Local HTTP Debug Server
		settingSection(
			"并发池与本地 HTTP 调试服务",
			"控制 Worker 并发处理规模与兼容原 ScanController 的本地 HTTP 接口",
			func() {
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
			},
			func() {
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
			},
			func() {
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
			},
			func() {
				if settingSwitchRow(
					settingRowMeta{
						Title:       "启动时自动开启本地 HTTP 调试服务",
						Description: "开启后暴露兼容原 ScanController 的 /scan/qrcode/* 内存调试接口。",
					},
					&m.settings.httpEnabled,
				) {
					changed = true
				}
			},
			func() {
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
			},
			func() {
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
			},
			func() {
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
			},
			func() {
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
			},
		)

		// Section 3: Desktop Behavior & Rolling Logs
		settingSection(
			"桌面行为与日志滚动",
			"控制启动自动监控、系统托盘驻留及本地日志文件切片策略",
			func() {
				if settingSwitchRow(
					settingRowMeta{
						Title:       "启动应用时自动开始监控",
						Description: "监听目录与远程上传地址均已配置时，打开程序即自动启动目录监控。",
					},
					&m.settings.autoStartMonitor,
				) {
					changed = true
				}
			},
			func() {
				if settingSwitchRow(
					settingRowMeta{
						Title:       "关闭窗口时最小化到系统托盘",
						Description: "点击关闭按钮隐藏至托盘继续后台监控，右键托盘菜单可彻底退出程序。",
					},
					&m.settings.minimizeToTray,
				) {
					changed = true
				}
			},
			func() {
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
			},
			func() {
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
			},
			func() {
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
			},
			func() {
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
			},
		)

		modelDir := strings.TrimSpace(m.settings.qr.ModelDir)
		if modelDir == "" {
			modelDir = config.Default().QRCode.ModelDir
		}
		ui.Row().FillWidth().PadTop(4).Children(func() {
			ui.Text("model落盘路径：" + modelDir).FontSize(12).Muted()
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
	if err := m.deps.SaveConfig(m.deps.ConfigPath, next); err != nil {
		m.setBanner("保存配置文件失败: "+err.Error(), true)
		return
	}

	m.deps.Config = next
	if m.deps.OnConfigChange != nil {
		m.deps.OnConfigChange(next)
	}
	if m.deps.Pipeline != nil {
		bar := barcode.NewRecognizer(next.Barcode.Formats, next.Barcode.TryHarder, nil)
		m.deps.Pipeline.UpdateConfig(next, bar)
	}
	if m.deps.Manager != nil {
		m.deps.Manager.UpdateConfig(next)
		if m.deps.Manager.Running() {
			if resetDefault {
				m.setBanner("已恢复默认参数并保存；监听目录或并发线程调整将在下次重启监控后生效", false)
			} else {
				m.setBanner("配置已自动保存；监听目录或并发线程调整将在下次重启监控后生效", false)
			}
			return
		}
	}
	if resetDefault {
		m.setBanner("已恢复默认参数并保存至 "+m.deps.ConfigPath, false)
		return
	}
	m.setBanner("配置已自动保存至 "+m.deps.ConfigPath, false)
}
