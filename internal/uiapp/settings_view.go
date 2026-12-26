package uiapp

import (
	"fmt"
	"math"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"micros-scan/internal/config"
)

var settingsCategories = []settingsCategory{
	settingsCatListen,
	settingsCatWorker,
	settingsCatHTTP,
	settingsCatDesktop,
}

func settingsCategoryLabel(cat settingsCategory) string {
	switch cat {
	case settingsCatListen:
		return "监听与上传"
	case settingsCatWorker:
		return "并发与队列"
	case settingsCatHTTP:
		return "HTTP 调试"
	case settingsCatDesktop:
		return "桌面与日志"
	default:
		return ""
	}
}

func (m *Model) renderSettingsView() {
	m.settings.initControls()
	changed := false

	theme := ui.PageTheme()
	rim := theme.Foreground
	rim.Alpha *= 0.12

	trimmedQuery := strings.ToLower(strings.TrimSpace(m.settings.searchQuery))

	ui.Column().FillWidth().Gap(settingSectionGap).Children(func() {
		// Full-width top bar: category segmented control + search input.
		ui.Flow().FillWidth().Items(ui.Center).Gap(12).Children(func() {
			if ui.Choice(&m.settings.activeCategory, settingsCategories, settingsCategoryLabel).Changed() {
				if m.settings.searchQuery != "" {
					m.settings.searchQuery = ""
				}
				m.settings.resetConfirmOpen = false
			}
			searchTextField(&m.settings.searchQuery, "搜索配置项", "搜索配置项（如：端口、日志、托盘、超时）")
			trimmedQuery = strings.ToLower(strings.TrimSpace(m.settings.searchQuery))
		})

		// Main content area rendered at 100% width inside app.go's outer scroll.
		if trimmedQuery != "" {
			matched := searchSettingsItems(m, trimmedQuery, &changed)
			if len(matched) == 0 {
				settingSection(
					"搜索结果 (0 项)",
					"未找到匹配的配置项，请尝试其他关键词或清除搜索框。",
					func() {
						ui.Row().FillWidth().PadX(settingRowPadX).PadY(24).Items(ui.Center).Gap(12).Children(func() {
							ui.Text("没有匹配「" + strings.TrimSpace(m.settings.searchQuery) + "」的配置项").FontSize(13).Muted().Grow(1).Basis(0)
							if softButton("清除搜索", "清除搜索", false) {
								m.settings.searchQuery = ""
							}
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
		} else {
			switch m.settings.activeCategory {
			case settingsCatListen:
				settingSectionWithExtra(
					"目录监听与远程上传",
					"配置扫描仪落盘目录、结果归档目录及远程接收接口",
					func() {
						ui.Text("带 * 为启动监控必填项 · 修改自动保存").FontSize(settingDescFontSize).Muted()
					},
					settingsItemsFor(m, settingsCatListen, settingsGroupListenMain, &changed)...,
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
				advRows := settingsItemsFor(m, settingsCatListen, settingsGroupListenAdvanced, &changed)
				settingCollapsibleSection(
					"高级参数：轮询、超时与文件稳定检测",
					fmt.Sprintf("%d 项", len(advRows)),
					advSummary,
					&m.settings.advancedListenOpen,
					advRows...,
				)

			case settingsCatWorker:
				settingSection(
					"并发与队列",
					"控制 Worker 并发处理规模与停机排空时长",
					settingsItemsFor(m, settingsCatWorker, settingsGroupWorker, &changed)...,
				)

			case settingsCatHTTP:
				settingSection(
					"本地 HTTP 调试服务",
					"开启后暴露兼容原 ScanController 的本地内存调试接口",
					settingsItemsFor(m, settingsCatHTTP, settingsGroupHTTPToggle, &changed)...,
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
						settingsItemsFor(m, settingsCatHTTP, settingsGroupHTTPDetail, &changed)...,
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
						Radius(theme.Metrics.RadiusSurface).
						Shadow(gfx.ShadowXS).
						Items(ui.Center).
						Gap(12).
						Children(func() {
							ui.Wrap("当前处于关闭状态，开启后可配置监听地址、端口、上下文路径与单图上限。").FontSize(settingDescFontSize).Muted().Grow(1).Basis(0)
							ui.Text(fmt.Sprintf("%s:%d", host, int(math.Round(m.settings.httpPort)))).Mono().FontSize(settingDescFontSize).Muted().Shrink(0)
						})
				}

			case settingsCatDesktop:
				settingSection(
					"桌面行为",
					"控制开机自启、窗口关闭与系统托盘驻留策略",
					settingsItemsFor(m, settingsCatDesktop, settingsGroupDesktopBehavior, &changed)...,
				)
				settingSection(
					"日志滚动策略",
					"控制本地日志文件落盘路径、级别与自动清理周期",
					settingsItemsFor(m, settingsCatDesktop, settingsGroupDesktopLogging, &changed)...,
				)
			}
		}

		// Bottom lightweight reset bar with inline two-step confirmation.
		ui.Divider()
		ui.Row().FillWidth().PadX(2).Items(ui.Center).Gap(12).Children(func() {
			ui.Text("修改后自动保存至配置文件").FontSize(settingDescFontSize).Muted().Grow(1).Basis(0)
			if !m.settings.resetConfirmOpen {
				if softButton("恢复默认参数", "恢复默认参数", false) {
					m.settings.resetConfirmOpen = true
				}
			} else {
				ui.Row().Shrink(0).Items(ui.Center).Gap(8).Children(func() {
					if softButton("取消", "取消恢复默认", false) {
						m.settings.resetConfirmOpen = false
					}
					if ui.Button("确认恢复默认").Danger().Small().Clicked() {
						m.settings.loadFromConfig(config.Default())
						m.resetUploadTestState()
						m.saveSettings(true)
						m.settings.resetConfirmOpen = false
					}
				})
			}
		})
	})

	if changed {
		m.saveSettings(false)
	}
}
