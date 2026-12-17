package uiapp

import (
	"fmt"
	"log/slog"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/pagination"

	"micros-scan/internal/logging"
)

type logsState struct {
	levelFilter string
	keyword     string
	pager       pagination.State
}

type indexedLog struct {
	idx   int
	entry logging.Entry
}

func (m *Model) renderLogsView() {
	levels := []string{"ALL", "DEBUG", "INFO", "WARN", "ERROR"}

	minLevel := slog.LevelDebug
	switch m.logs.levelFilter {
	case "INFO":
		minLevel = slog.LevelInfo
	case "WARN":
		minLevel = slog.LevelWarn
	case "ERROR":
		minLevel = slog.LevelError
	}

	entries := m.deps.LogBuffer.Snapshot(minLevel, m.logs.keyword, true)
	indexed := make([]indexedLog, len(entries))
	for i, e := range entries {
		indexed[i] = indexedLog{idx: i, entry: e}
	}
	pageLogs, currentPage, _ := paginateSlice(indexed, m.logs.pager.Page, m.logs.pager.PageSize)
	m.logs.pager.Page = currentPage

	ui.Column().FillWidth().Gap(settingSectionGap).Children(func() {
		settingSectionWithExtra(
			fmt.Sprintf("实时日志 (%d 条)", len(entries)),
			"展示带 trace_id 的处理日志，支持自定义每页展示条数；完整滚动日志同步写入本地日志目录",
			func() {
				if ui.Button("清空视图").Outline().Clicked() {
					m.deps.LogBuffer.Clear()
					m.logs.pager.Page = 1
					m.clearErrorBanner()
				}
				if ui.Button("打开日志目录").Outline().Clicked() {
					if err := m.deps.Platform.OpenFolder(m.deps.Config.Logging.Dir); err != nil {
						m.setBanner("打开日志目录失败: "+err.Error(), true)
					}
				}
			},
			func() {
				if settingChoiceRow(
					settingRowMeta{
						Title:       "日志级别筛选",
						Description: "过滤实时日志视图显示的最低日志级别。",
					},
					&m.logs.levelFilter,
					levels,
					nil,
				) {
					m.logs.pager.Page = 1
				}
			},
			func() {
				if settingTextRow(
					settingRowMeta{
						Title:       "关键词过滤",
						Description: "按文件名、trace_id 或日志正文实时过滤。",
					},
					&m.logs.keyword,
					"输入文件名、trace_id 或正文关键词",
					300,
				) {
					m.logs.pager.Page = 1
				}
			},
			func() {
				if len(indexed) == 0 {
					ui.Row().FillWidth().PadX(settingRowPadX).PadY(18).Children(func() {
						ui.Text("当前筛选条件下暂无日志记录。").FontSize(settingDescFontSize).Muted()
					})
					return
				}
				ui.Column().FillWidth().Children(func() {
					first := true
					ui.Each(pageLogs, func(item indexedLog) int { return item.idx }, func(item indexedLog) {
						if !first {
							ui.Divider()
						}
						first = false
						renderLogLine(item.idx, item.entry)
					})
					ui.Divider()
					renderPaginationFooter("实时日志分页", &m.logs.pager, len(indexed))
				})
			},
		)
	})
}

func renderLogLine(idx int, e logging.Entry) {
	ui.Row().FillWidth().PadX(settingRowPadX).PadY(10).Items(ui.Center).Gap(10).Children(func() {
		ts := e.Time.Format("15:04:05.000")
		ui.Text(ts).FontSize(settingDescFontSize).Muted()
		levelText := "DEBUG"
		switch {
		case e.Level >= slog.LevelError:
			levelText = "ERROR"
			ui.Badge(levelText).Danger()
		case e.Level >= slog.LevelWarn:
			levelText = "WARN"
			ui.Badge(levelText).Secondary()
		case e.Level >= slog.LevelInfo:
			levelText = "INFO"
			ui.Badge(levelText).Primary()
		default:
			ui.Badge(levelText).Secondary()
		}
		ui.Text("[" + e.TraceID + "]").FontSize(settingDescFontSize).Muted()
		msg := e.Message
		if e.Attrs != "" {
			msg += " | " + e.Attrs
		}
		fullTooltip := fmt.Sprintf("%s [%s] [%s] %s", ts, levelText, e.TraceID, msg)
		ui.Text(msg).
			FontSize(settingDescFontSize).
			Grow(1).
			Basis(0).
			Ellipsis().
			HitWith(ui.ID(), fmt.Sprintf("日志详情:%d", idx), gfx.HitOptions{SkipFocus: true}).
			Tooltip(fullTooltip)
	})
}
