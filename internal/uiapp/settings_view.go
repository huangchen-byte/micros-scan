package uiapp

import (
	"fmt"
	"math"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"micros-scan/internal/config"
)

func (m *Model) renderSettingsView() {
	m.settings.initControls()
	changed := false
	rows := &settingsRowBinder{m: m, changed: &changed}

	theme := ui.PageTheme()
	rim := theme.Foreground
	rim.Alpha *= 0.12
	hoverBg := theme.Foreground
	hoverBg.Alpha = 0.05
	pressedBg := theme.Foreground
	pressedBg.Alpha = 0.10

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
							Radius(theme.Metrics.RadiusControl).
							Pressed(ui.Look{}.Background(pressedBg)).
							Focus(ui.Look{}.Ring(3, theme.Ring))
						if active {
							btn = btn.Background(theme.Muted).Border(1, rim).Hover(ui.Look{}.Background(pressedBg))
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
						searchCatalog := rows.searchCatalog()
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
							rows.rowReadPath,
							rows.rowBackPath,
							rows.rowUploadAddr,
							rows.rowRemoteSavePath,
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
							rows.rowPollInterval,
							rows.rowUploadRetry,
							rows.rowConnectTimeout,
							rows.rowReadTimeout,
							rows.rowStableDelay,
							rows.rowStableRetries,
							rows.rowAllowedExt,
							rows.rowScanExisting,
						)

					case settingsCatWorker:
						settingSection(
							"并发处理池",
							"控制 Worker 并发处理规模与停机排空时长",
							rows.rowConcurrency,
							rows.rowQueueSize,
							rows.rowShutdownWait,
						)

					case settingsCatHTTP:
						settingSection(
							"本地 HTTP 调试服务",
							"开启后暴露兼容原 ScanController 的本地内存调试接口",
							rows.rowHTTPEnabled,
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
								rows.rowHTTPHost,
								rows.rowHTTPPort,
								rows.rowHTTPContextPath,
								rows.rowHTTPMaxFileMB,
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
						desktopRows := []func(){rows.rowAutoStart}
						if m.settings.autoStart {
							desktopRows = append(desktopRows, rows.rowStartMinimized)
						}
						desktopRows = append(desktopRows, rows.rowMinimizeToTray)
						settingSection(
							"桌面行为",
							"控制开机自启、窗口关闭与系统托盘驻留策略",
							desktopRows...,
						)
						settingSection(
							"日志滚动策略",
							"控制本地日志文件落盘路径、级别与自动清理周期",
							rows.rowLogDir,
							rows.rowLogLevel,
							rows.rowLogMaxSize,
							rows.rowLogMaxAge,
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
