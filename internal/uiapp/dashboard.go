package uiapp

import (
	"context"
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"micros-scan/internal/service"
)

func (m *Model) renderDashboard() {
	var records []service.TaskRecord
	var stats service.Stats
	running := false
	if m.deps.Manager != nil {
		running = m.deps.Manager.Running()
		records, stats = m.deps.Manager.Snapshot()
	}

	ui.Column().FillWidth().Gap(settingSectionGap).Children(func() {
		// Section 1: Monitor control & runtime directories
		settingSectionWithExtra(
			"运行控制与目录",
			m.engineSummaryText(),
			func() {
				if running {
					if ui.Button("停止监控").Danger().Clicked() {
						m.deps.Manager.Stop()
						m.clearErrorBanner()
					}
				} else {
					if ui.Button("开始监控").Primary().Clicked() {
						if m.deps.Manager == nil {
							m.setBanner("监控服务未初始化", true)
						} else if err := m.deps.Manager.Start(context.Background()); err != nil {
							m.setBanner("启动监控失败: "+err.Error(), true)
						} else {
							m.clearErrorBanner()
						}
					}
				}
			},
			func() {
				settingPathRow(
					settingRowMeta{
						Title:       "监听目录",
						Description: "扫描仪落盘图片的监控路径",
					},
					m.deps.Config.Listen.ReadPath,
					settingPathOptions{
						ButtonText: "打开监听目录",
						EmptyText:  "未配置",
						OnPick: func() {
							if err := m.deps.Platform.OpenFolder(m.deps.Config.Listen.ReadPath); err != nil {
								m.setBanner("打开监听目录失败: "+err.Error(), true)
							}
						},
					},
				)
			},
			func() {
				settingPathRow(
					settingRowMeta{
						Title:       "备份目录",
						Description: "处理后按结果加前缀归档的路径",
					},
					m.deps.Config.Listen.BackPath,
					settingPathOptions{
						ButtonText: "打开备份目录",
						EmptyText:  "未配置（处理后直接删除）",
						OnPick: func() {
							if err := m.deps.Platform.OpenFolder(m.deps.Config.Listen.BackPath); err != nil {
								m.setBanner("打开备份目录失败: "+err.Error(), true)
							}
						},
					},
				)
			},
			func() {
				settingInfoRow(
					settingRowMeta{
						Title:       "上传接口",
						Description: "识别完成后自动上传图片与编码的远程地址",
					},
					m.deps.Config.Listen.EffectiveUploadURL(),
					"未配置",
				)
			},
		)

		// Stat summary strip
		ui.Row().FillWidth().Gap(10).Children(func() {
			renderStatCard("总处理", stats.Total, ui.PageTheme().Foreground)
			renderStatCard("上传成功", stats.Success, ui.PageTheme().Success)
			renderStatCard("上传失败", stats.Failed, ui.PageTheme().Danger)
			renderStatCard("识别异常", stats.Error, ui.PageTheme().Danger)
			renderStatCard("队列待处理", stats.InQueue, ui.PageTheme().Foreground)
		})

		// Section 2: Recent task records
		settingSection(
			fmt.Sprintf("最近处理记录 (%d)", len(records)),
			"支持对上传失败或未识别的归档文件一键重新处理",
			func() {
				if len(records) == 0 {
					ui.Row().FillWidth().PadX(settingRowPadX).PadY(18).Children(func() {
						ui.Text("暂无处理记录，启动监控并向监听目录投放图片后将在此实时显示。").FontSize(settingDescFontSize).Muted()
					})
					return
				}
				ui.Column().FillWidth().Children(func() {
					first := true
					ui.Each(records, func(r service.TaskRecord) string { return r.ID }, func(r service.TaskRecord) {
						if !first {
							ui.Divider()
						}
						first = false
						m.renderRecordRow(r)
					})
				})
			},
		)
	})
}

func (m *Model) engineSummaryText() string {
	qrMsg := "未加载"
	if m.deps.Pipeline != nil && m.deps.Pipeline.QR() != nil {
		qrMsg = m.deps.Pipeline.QR().StatusMessage()
	}
	return fmt.Sprintf("二维码引擎: %s | 轮询间隔: %dms", qrMsg, m.deps.Config.Listen.PollIntervalMS)
}

func renderStatCard(label string, value int64, accent ui.Color) {
	theme := ui.PageTheme()
	rim := theme.Foreground
	rim.Alpha *= 0.12

	ui.Column().
		Grow(1).
		Basis(0).
		PadX(16).
		PadY(12).
		Gap(4).
		Background(theme.Card).
		Border(1, rim).
		Radius(theme.Metrics.RadiusSurface + 2).
		Children(func() {
			ui.Text(label).FontSize(settingDescFontSize).Muted()
			ui.Text(fmt.Sprintf("%d", value)).FontSize(22).Weight(gfx.WeightSemibold).Color(accent)
		})
}

func (m *Model) renderRecordRow(r service.TaskRecord) {
	ui.Row().FillWidth().PadX(settingRowPadX).PadY(12).Items(ui.Center).Gap(12).Children(func() {
		switch r.Status {
		case service.StatusSuccess:
			ui.Badge("成功").Success()
		case service.StatusFailed:
			ui.Badge("上传失败").Danger()
		default:
			ui.Badge("识别异常").Danger()
		}

		title := fmt.Sprintf("%s  |  %s  |  %dms", r.Timestamp.Format("15:04:05"), r.FileName, r.DurationMS)
		detail := fmt.Sprintf("TID:%s", r.TraceID)
		if r.RecognizedCode != "" {
			detail += fmt.Sprintf(" | 结果: %s (%s)", r.RecognizedCode, r.Engine)
		}
		if r.ErrorMsg != "" {
			detail += " | " + r.ErrorMsg
		}
		fullTooltip := title + "\n" + detail

		ui.Column().
			Grow(1).
			Basis(0).
			Gap(2).
			HitWith(ui.ID(), "处理记录:"+r.ID, gfx.HitOptions{SkipFocus: true}).
			Tooltip(fullTooltip).
			Children(func() {
				ui.Text(title).FontSize(13).Weight(gfx.WeightSemibold).Ellipsis()
				ui.Text(detail).FontSize(settingDescFontSize).Muted().Ellipsis()
			})

		if r.Status != service.StatusSuccess && r.ArchivePath != "" {
			if ui.Button("重试").Outline().Small().Clicked() {
				if err := m.deps.Manager.RetryRecord(r.ID); err != nil {
					m.setBanner("重试任务失败: "+err.Error(), true)
				} else {
					m.clearErrorBanner()
				}
			}
		}
	})
}
