package uiapp

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/ui"

	"micros-scan/internal/config"
)

type settingSearchItem struct {
	keywords string
	render   func()
}

type settingsRowBinder struct {
	m       *Model
	changed *bool
}

var settingsLogLevels = []string{"debug", "info", "warn", "error"}

func (b *settingsRowBinder) markChanged() {
	*b.changed = true
}

func (b *settingsRowBinder) rowReadPath() {
	m := b.m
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

func (b *settingsRowBinder) rowBackPath() {
	m := b.m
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
				b.markChanged()
			},
		},
	)
}

func (b *settingsRowBinder) rowUploadAddr() {
	m := b.m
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
								b.markChanged()
								m.resetUploadTestState()
							}
						})
					})
					ui.Row().Width(136).Items(ui.Center).Gap(6).Children(func() {
						ui.Text("端口").FontSize(12).Muted()
						if ui.TextField(&m.settings.uploadPort, "远程上传端口", strconv.Itoa(config.DefaultUploadPort)).Grow(1).Changed() {
							b.markChanged()
							m.resetUploadTestState()
						}
					})
					ui.Row().Grow(3).Basis(0).Items(ui.Center).Gap(6).Children(func() {
						ui.Text("路径").FontSize(12).Muted()
						if ui.TextField(&m.settings.uploadPath, "远程上传路径", config.DefaultUploadPath).Grow(1).Changed() {
							b.markChanged()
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

func (b *settingsRowBinder) rowRemoteSavePath() {
	settingInfoRow(
		settingRowMeta{
			Title:       "服务器存储路径",
			Description: "上传请求体中的 uploadPath 字段，默认界面只读展示。",
		},
		b.m.settings.remoteSavePath,
		config.DefaultRemoteSavePath,
	)
}

func (b *settingsRowBinder) rowPollInterval() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "轮询间隔 (ms)",
			Description: "目录扫描周期，范围 100 至 600000 ms，默认 1000 ms。",
		},
		b.m.settings.numPollIntervalMS,
		&b.m.settings.pollIntervalMS,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowUploadRetry() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "上传重试次数",
			Description: "非 HTTP 200 或网络异常时指数退避重试次数，范围 0 至 20，默认 3。",
		},
		b.m.settings.numUploadRetryCount,
		&b.m.settings.uploadRetryCount,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowConnectTimeout() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "连接超时 (ms)",
			Description: "建立 HTTP 连接超时时间，范围 100 至 60000 ms，默认 1000 ms。",
		},
		b.m.settings.numConnectTimeoutMS,
		&b.m.settings.connectTimeoutMS,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowReadTimeout() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "读取超时 (ms)",
			Description: "等待服务端响应超时时间，范围 500 至 120000 ms，默认 5000 ms。",
		},
		b.m.settings.numReadTimeoutMS,
		&b.m.settings.readTimeoutMS,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowStableDelay() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "稳定检测间隔 (ms)",
			Description: "检测扫描仪是否写完文件的间隔，范围 0 至 10000 ms，默认 300 ms。",
		},
		b.m.settings.numStableCheckDelayMS,
		&b.m.settings.stableCheckDelayMS,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowStableRetries() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "稳定检测次数",
			Description: "连续两次文件大小与修改时间一致即判定稳定，范围 0 至 100，默认 10。",
		},
		b.m.settings.numStableCheckRetries,
		&b.m.settings.stableCheckRetries,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowAllowedExt() {
	m := b.m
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

func (b *settingsRowBinder) rowScanExisting() {
	if settingSwitchRow(
		settingRowMeta{
			Title:       "启动监控时扫描存量图片",
			Description: "开启后会处理目录内已存在的历史图片；关闭时仅处理启动后新落盘的文件。",
		},
		&b.m.settings.scanExistingOnStart,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowConcurrency() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "并发 Worker 数",
			Description: "同时处理的图片数，建议不超过 CPU 核数，范围 1 至 64，默认 2。",
		},
		b.m.settings.numConcurrency,
		&b.m.settings.concurrency,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowQueueSize() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "队列容量",
			Description: "待处理任务缓冲队列上限，范围 10 至 10000，默认 200。",
		},
		b.m.settings.numQueueSize,
		&b.m.settings.queueSize,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowShutdownWait() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "停机等待 (秒)",
			Description: "停止监控时等待在途任务排空的最长时间，范围 0 至 300 秒，默认 30 秒。",
		},
		b.m.settings.numShutdownWaitSec,
		&b.m.settings.shutdownWaitSec,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowHTTPEnabled() {
	if settingSwitchRow(
		settingRowMeta{
			Title:       "启动时自动开启本地 HTTP 调试服务",
			Description: "开启后暴露兼容原 ScanController 的 /scan/qrcode/* 内存调试接口。",
		},
		&b.m.settings.httpEnabled,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowHTTPHost() {
	if settingTextRow(
		settingRowMeta{
			Title:       "监听地址",
			Description: "本地调试服务绑定地址，默认 127.0.0.1 仅允许本机访问。",
		},
		&b.m.settings.httpHost,
		"127.0.0.1",
		220,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowHTTPPort() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "监听端口",
			Description: "本地 HTTP 调试服务端口，范围 1 至 65535，默认 51706。",
		},
		b.m.settings.numHTTPPort,
		&b.m.settings.httpPort,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowHTTPContextPath() {
	if settingTextRow(
		settingRowMeta{
			Title:       "上下文路径",
			Description: "调试接口根路径前缀，默认 /scan-config。",
		},
		&b.m.settings.httpContextPath,
		"/scan-config",
		220,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowHTTPMaxFileMB() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "单图上限 (MB)",
			Description: "调试接口单次上传图片大小限制，范围 1 至 200 MB，默认 10 MB。",
		},
		b.m.settings.numHTTPMaxFileMB,
		&b.m.settings.httpMaxFileMB,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowAutoStart() {
	if settingSwitchRow(
		settingRowMeta{
			Title:       "开机自动启动",
			Description: "登录操作系统时自动启动 Micros Scan。",
		},
		&b.m.settings.autoStart,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowStartMinimized() {
	if settingSwitchRow(
		settingRowMeta{
			Title:       "开机启动时最小化到托盘",
			Description: "开机自启拉起时隐藏主窗口至系统托盘，若托盘不可用则自动显示主窗口。",
		},
		&b.m.settings.startMinimized,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowMinimizeToTray() {
	if settingSwitchRow(
		settingRowMeta{
			Title:       "关闭窗口时最小化到系统托盘",
			Description: "点击关闭按钮隐藏至托盘继续后台监控，右键托盘菜单可彻底退出程序。",
		},
		&b.m.settings.minimizeToTray,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowLogDir() {
	m := b.m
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

func (b *settingsRowBinder) rowLogLevel() {
	if settingChoiceRow(
		settingRowMeta{
			Title:       "日志级别",
			Description: "控制落盘及实时日志视图输出的最低级别，默认 INFO。",
		},
		&b.m.settings.logLevel,
		settingsLogLevels,
		func(v string) string { return strings.ToUpper(v) },
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowLogMaxSize() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "单文件上限 (MB)",
			Description: "单个日志文件超过上限后自动切片归档，范围 1 至 2048 MB，默认 100 MB。",
		},
		b.m.settings.numLogMaxSizeMB,
		&b.m.settings.logMaxSizeMB,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) rowLogMaxAge() {
	if settingNumberRow(
		settingRowMeta{
			Title:       "日志保留天数",
			Description: "超期归档日志自动清理，0 表示不自动清理，范围 0 至 3650 天，默认 30 天。",
		},
		b.m.settings.numLogMaxAgeDays,
		&b.m.settings.logMaxAgeDays,
	) {
		b.markChanged()
	}
}

func (b *settingsRowBinder) searchCatalog() []settingSearchItem {
	catalog := []settingSearchItem{
		{keywords: "监听目录 scanImg read_path 路径 扫描", render: b.rowReadPath},
		{keywords: "备份目录 归档 删除 back_path 路径", render: b.rowBackPath},
		{keywords: "远程上传地址 IP 端口 路径 url http upload", render: b.rowUploadAddr},
		{keywords: "服务器存储路径 uploadPath remote_save_path 远程 目录", render: b.rowRemoteSavePath},
		{keywords: "轮询间隔 ms 扫描周期 poll", render: b.rowPollInterval},
		{keywords: "上传重试次数 退避 重试 retry", render: b.rowUploadRetry},
		{keywords: "连接超时 ms http 超时 connect timeout", render: b.rowConnectTimeout},
		{keywords: "读取超时 ms 响应 超时 read timeout", render: b.rowReadTimeout},
		{keywords: "稳定检测间隔 ms 写完 文件 stable delay", render: b.rowStableDelay},
		{keywords: "稳定检测次数 连续 文件 stable retries", render: b.rowStableRetries},
		{keywords: "允许扩展名 后缀 jpg png bmp tif 白名单 ext", render: b.rowAllowedExt},
		{keywords: "启动监控时扫描存量图片 历史 存量 scan existing", render: b.rowScanExisting},
		{keywords: "并发 Worker 数 线程 CPU concurrency", render: b.rowConcurrency},
		{keywords: "队列容量 缓冲 任务 queue", render: b.rowQueueSize},
		{keywords: "停机等待 秒 排空 优雅关闭 shutdown", render: b.rowShutdownWait},
		{keywords: "启动时自动开启本地 HTTP 调试服务 ScanController 开关 http", render: b.rowHTTPEnabled},
		{keywords: "监听地址 127.0.0.1 host http 调试", render: b.rowHTTPHost},
		{keywords: "监听端口 51706 port http 调试", render: b.rowHTTPPort},
		{keywords: "上下文路径 scan-config 前缀 context http", render: b.rowHTTPContextPath},
		{keywords: "单图上限 MB 大小 限制 http", render: b.rowHTTPMaxFileMB},
		{keywords: "开机自动启动 开机自启 自启动 登录 启动 autostart startup", render: b.rowAutoStart},
		{keywords: "关闭窗口时最小化到系统托盘 托盘 后台 tray", render: b.rowMinimizeToTray},
		{keywords: "日志目录 log 路径 dir", render: b.rowLogDir},
		{keywords: "日志级别 DEBUG INFO WARN ERROR level", render: b.rowLogLevel},
		{keywords: "单文件上限 MB 日志 切片 max size", render: b.rowLogMaxSize},
		{keywords: "日志保留天数 清理 天 age", render: b.rowLogMaxAge},
	}
	if b.m.settings.autoStart {
		catalog = append(catalog, settingSearchItem{
			keywords: "开机启动时最小化到托盘 静默启动 托盘 隐藏 minimized autostart",
			render:   b.rowStartMinimized,
		})
	}
	return catalog
}
