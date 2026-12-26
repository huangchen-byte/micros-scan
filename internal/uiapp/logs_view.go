package uiapp

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/pagination"

	"micros-scan/internal/logging"
)

var logFilterLevels = []string{"ALL", "DEBUG", "INFO", "WARN", "ERROR"}

type logFilterKey struct {
	level   string
	keyword string
}

type logsState struct {
	levelFilter string
	keyword     string
	pager       pagination.State
	cache       versionedListCache[indexedLog, logFilterKey]
}

type indexedLog struct {
	idx   int
	entry logging.Entry
}

func (m *Model) refreshLogsCache() {
	var ver uint64
	if m.deps.LogBuffer != nil {
		ver = m.deps.LogBuffer.Version()
	}
	key := logFilterKey{level: m.logs.levelFilter, keyword: m.logs.keyword}
	if m.logs.cache.IsValid(ver, key) {
		return
	}

	minLevel := slog.LevelDebug
	switch m.logs.levelFilter {
	case "INFO":
		minLevel = slog.LevelInfo
	case "WARN":
		minLevel = slog.LevelWarn
	case "ERROR":
		minLevel = slog.LevelError
	}

	var entries []logging.Entry
	if m.deps.LogBuffer != nil {
		entries = m.deps.LogBuffer.Snapshot(minLevel, m.logs.keyword, true)
	}
	prevCount := len(m.logs.cache.items)
	indexed := m.logs.cache.items[:0]
	for i, e := range entries {
		indexed = append(indexed, indexedLog{idx: i, entry: e})
	}
	title := m.logs.cache.title
	if !m.logs.cache.ready || prevCount != len(indexed) {
		title = fmt.Sprintf("实时日志 (%d 条)", len(indexed))
	}
	m.logs.cache.Store(ver, key, indexed, title)
}

func (m *Model) renderLogsView() {
	m.refreshLogsCache()
	indexed := m.logs.cache.items
	pageLogs, currentPage, _ := paginateSlice(indexed, m.logs.pager.Page, m.logs.pager.PageSize)
	m.logs.pager.Page = currentPage
	hasFilter := m.logs.levelFilter != "ALL" || strings.TrimSpace(m.logs.keyword) != ""

	ui.Column().FillWidth().Gap(settingSectionGap).Children(func() {
		// Compact single-row filter toolbar
		ui.Flow().FillWidth().Items(ui.Center).Gap(12).Children(func() {
			if ui.Choice(&m.logs.levelFilter, logFilterLevels, nil).Changed() {
				m.logs.pager.Page = 1
				clear(m.expandedLogs)
			}
			if searchTextField(&m.logs.keyword, "关键词过滤", "按文件名、trace_id 或正文关键词过滤") {
				m.logs.pager.Page = 1
				clear(m.expandedLogs)
			}
		})

		settingSectionWithExtra(
			m.logs.cache.title,
			"",
			func() {
				if softButton("打开目录", "打开日志目录", false) {
					if err := m.deps.Platform.OpenFolder(m.activeConfig().Logging.Dir); err != nil {
						m.setBanner("打开日志目录失败: "+err.Error(), true)
					}
				}
				if ui.Button("清空视图").Ghost().Small().Clicked() {
					if m.deps.LogBuffer != nil {
						m.deps.LogBuffer.Clear()
					}
					m.logs.pager.Page = 1
					clear(m.expandedLogs)
					m.clearErrorBanner()
				}
			},
			func() {
				if len(indexed) == 0 {
					ui.Row().FillWidth().PadX(settingRowPadX).PadY(18).Items(ui.Center).Gap(12).Children(func() {
						ui.Text("当前筛选条件下暂无日志记录。").FontSize(settingDescFontSize).Muted().Grow(1).Basis(0)
						if hasFilter {
							if softButton("重置筛选", "重置筛选", false) {
								m.logs.levelFilter = "ALL"
								m.logs.keyword = ""
								m.logs.pager.Page = 1
								clear(m.expandedLogs)
							}
						}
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
						m.renderLogLine(item.idx, item.entry)
					})
					ui.Divider()
					renderPaginationFooter("实时日志分页", &m.logs.pager, len(indexed))
				})
			},
		)
	})
}

func (m *Model) renderLogLine(idx int, e logging.Entry) {
	theme := ui.PageTheme()
	expanded := m.expandedLogs[idx]
	ts := e.Time.Format("15:04:05.000")

	levelText := "DEBUG"
	pillKind := pillMuted
	switch {
	case e.Level >= slog.LevelError:
		levelText = "ERROR"
		pillKind = pillDanger
	case e.Level >= slog.LevelWarn:
		levelText = "WARN"
		pillKind = pillWarning
	case e.Level >= slog.LevelInfo:
		levelText = "INFO"
		pillKind = pillInfo
	}

	msg := e.Message
	if e.Attrs != "" {
		msg += " | " + e.Attrs
	}
	fullTooltip := fmt.Sprintf("%s [%s] [%s] %s", ts, levelText, e.TraceID, msg)

	fullLog := fmt.Sprintf("[%s] [%s] [%s] %s", e.Time.Format("2006-01-02 15:04:05.000"), levelText, e.TraceID, e.Message)
	if e.Attrs != "" {
		fullLog += "\n" + e.Attrs
	}

	chevron := iconChevronRight
	if expanded {
		chevron = settingChevronDownIcon
	}

	rowBtn := ui.ButtonBase(fmt.Sprintf("日志详情:%d", idx)).
		FillWidth().
		PadX(settingRowPadX).
		PadY(10).
		Focus(ui.Look{}.Ring(3, theme.Ring)).
		Tooltip(fullTooltip).
		TooltipOn(ui.TooltipBottom).
		Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
				ui.Icon(chevron).Size(14, 14).Muted().Shrink(0)
				ui.Text(ts).FontSize(settingDescFontSize).Muted().Width(86).Shrink(0)
				ui.Row().Width(74).Shrink(0).Items(ui.Center).Children(func() {
					statusPill(pillKind, levelText)
				})
				ui.Text("[" + e.TraceID + "]").FontSize(settingDescFontSize).Muted().Width(82).Shrink(0).Ellipsis()
				ui.Text(msg).FontSize(settingDescFontSize).Grow(1).Basis(0).Ellipsis()
			})
		})
	if rowBtn.Clicked() {
		if m.expandedLogs == nil {
			m.expandedLogs = make(map[int]bool)
		}
		expanded = !expanded
		if expanded {
			m.expandedLogs[idx] = true
		} else {
			delete(m.expandedLogs, idx)
		}
	}

	smoothReveal(rowBtn, expanded, func() {
		ui.Column().FillWidth().PadLeft(44).PadRight(settingRowPadX).PadBottom(12).Children(func() {
			detailCodeBox(
				&m.logDetailSel,
				fullLog,
				e.Level >= slog.LevelError,
				"复制完整日志",
				fmt.Sprintf("复制日志:%d", idx),
				func() {
					m.copyPathToClipboard(fullLog, "完整日志")
				},
			)
		})
	})
}
