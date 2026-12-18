package uiapp

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/pagination"

	"micros-scan/internal/service"
	"micros-scan/internal/watcher"
)

const defaultListPageSize = 10

var listPageSizeOptions = []int{10, 20, 50, 100}

var zhPaginationLabels = pagination.Labels{
	Previous: "上一页",
	Next:     "下一页",
	Total:    "共",
	GoTo:     "跳至页码",
	PerPage:  "每页条数",
}

type versionedRecordMonitor interface {
	RecordsVersion() (uint64, service.Stats)
}

type dashboardRecordsCache struct {
	versioned  bool
	version    uint64
	hasTitle   bool
	filter     string
	allCount   int
	matchCount int
	filtered   []service.TaskRecord
	title      string
}

var dashboardRecordFilters = []string{
	"",
	string(service.StatusSuccess),
	string(service.StatusFailed),
	string(service.StatusError),
}

func dashboardRecordFilterLabel(v string) string {
	switch service.TaskStatus(v) {
	case service.StatusSuccess:
		return "上传成功"
	case service.StatusFailed:
		return "上传失败"
	case service.StatusError:
		return "识别异常"
	default:
		return "全部"
	}
}

func paginateSlice[T any](items []T, page, pageSize int) ([]T, int, int) {
	if pageSize <= 0 {
		pageSize = defaultListPageSize
	}
	totalPages := max((len(items)+pageSize-1)/pageSize, 1)
	if page < 1 {
		page = 1
	}
	if page > totalPages {
		page = totalPages
	}
	start := (page - 1) * pageSize
	if start >= len(items) {
		return nil, page, totalPages
	}
	end := min(start+pageSize, len(items))
	return items[start:end], page, totalPages
}

func renderPaginationFooter(label string, pager *pagination.State, total int) {
	if total <= 0 {
		return
	}
	if pager.PageSize <= 0 {
		pager.PageSize = defaultListPageSize
	}
	prevSize := pager.PageSize
	prevPage := max(pager.Page, 1)

	ui.Row().
		FillWidth().
		PadX(settingRowPadX).
		PadY(10).
		Items(ui.Center).
		Gap(12).
		Children(func() {
			ui.Text(fmt.Sprintf("共 %d 条", total)).FontSize(settingDescFontSize).Muted().Shrink(0)
			ui.Spacer()
			pagination.View(label, pager, pagination.Spec{
				Total:     total,
				ShowTotal: false,
				Labels:    zhPaginationLabels,
			})
			if ui.Select(
				&pager.PageSize,
				listPageSizeOptions,
				func(v int) string { return fmt.Sprintf("%d 条/页", v) },
			).Width(104).Label(label + "每页条数").Changed() {
				first := (prevPage - 1) * prevSize
				totalPages := max((total+pager.PageSize-1)/pager.PageSize, 1)
				pager.Page = min(first/pager.PageSize+1, totalPages)
			}
		})
}

func renderSuccessPill(label string) {
	theme := ui.PageTheme()
	bg := theme.Success
	if theme.Background.Red < 0.5 {
		bg.Alpha = 0.20
	} else {
		bg.Alpha = 0.12
	}
	ui.Row().
		PadX(9).
		PadY(2).
		Radius(gfx.RadiusFull).
		Background(bg).
		Items(ui.Center).
		Shrink(0).
		Children(func() {
			ui.Text(label).FontSize(theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Color(theme.Success)
		})
}

func (m *Model) updateDashboardRecordsCache(records []service.TaskRecord, version uint64, versioned bool) {
	filtered := m.recordsCache.filtered[:0]
	if m.recordStatusFilter == "" {
		filtered = append(filtered, records...)
	} else {
		for _, r := range records {
			if string(r.Status) == m.recordStatusFilter {
				filtered = append(filtered, r)
			}
		}
	}
	allCount := len(records)
	matchCount := len(filtered)
	if !m.recordsCache.hasTitle ||
		m.recordsCache.allCount != allCount ||
		m.recordsCache.matchCount != matchCount ||
		m.recordsCache.filter != m.recordStatusFilter {
		if m.recordStatusFilter != "" {
			m.recordsCache.title = fmt.Sprintf("最近处理记录 (%d / %d)", matchCount, allCount)
		} else {
			m.recordsCache.title = fmt.Sprintf("最近处理记录 (%d)", allCount)
		}
		m.recordsCache.hasTitle = true
	}
	m.recordsCache.versioned = versioned
	m.recordsCache.version = version
	m.recordsCache.filter = m.recordStatusFilter
	m.recordsCache.allCount = allCount
	m.recordsCache.matchCount = matchCount
	m.recordsCache.filtered = filtered
}

func (m *Model) renderDashboard() {
	var stats service.Stats
	running := false
	if m.deps.Manager != nil {
		running = m.deps.Manager.Running()
		if vm, ok := m.deps.Manager.(versionedRecordMonitor); ok {
			ver, st := vm.RecordsVersion()
			stats = st
			if !m.recordsCache.versioned || m.recordsCache.version != ver || m.recordsCache.filter != m.recordStatusFilter {
				records, snapStats := m.deps.Manager.Snapshot()
				stats = snapStats
				m.updateDashboardRecordsCache(records, ver, true)
			}
		} else {
			records, snapStats := m.deps.Manager.Snapshot()
			stats = snapStats
			m.updateDashboardRecordsCache(records, 0, false)
		}
	} else {
		m.updateDashboardRecordsCache(nil, 0, false)
	}

	ui.Column().FillWidth().Gap(settingSectionGap).Children(func() {
		// Section 1: Monitor control & runtime directories
		settingSectionWithExtra(
			"运行控制与目录",
			m.engineSummaryText(),
			func() {
				if m.monitorStopping.Load() {
					ui.Button("停止中...").Danger().Disabled(true)
				} else if running {
					if ui.Button("停止监控").Danger().Clicked() {
						m.StopMonitor()
					}
				} else {
					if ui.Button("开始监控").Primary().Clicked() {
						m.StartMonitor()
					}
				}
			},
			func() {
				settingPathRow(
					settingRowMeta{
						Title:       "监听目录",
						Description: "📌扫描仪落盘图片的监控路径",
					},
					m.deps.Config.Listen.ReadPath,
					settingPathOptions{
						ButtonText: "打开监听目录",
						EmptyText:  "未配置",
						AllowCopy:  true,
						OnPick: func() {
							if err := m.deps.Platform.OpenFolder(m.deps.Config.Listen.ReadPath); err != nil {
								m.setBanner("打开监听目录失败: "+err.Error(), true)
							}
						},
						OnCopy: func(path string) {
							m.copyPathToClipboard(path, "监听目录")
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
						AllowCopy:  true,
						OnPick: func() {
							if err := m.deps.Platform.OpenFolder(m.deps.Config.Listen.BackPath); err != nil {
								m.setBanner("打开备份目录失败: "+err.Error(), true)
							}
						},
						OnCopy: func(path string) {
							m.copyPathToClipboard(path, "备份目录")
						},
					},
				)
			},
			func() {
				m.renderUploadStatusRow()
			},
		)

		// Stat summary strip
		dirRemaining := m.listenDirRemainingCount()
		ui.Row().FillWidth().Gap(10).Children(func() {
			renderStatCard("总处理", "本次运行期间已处理完成的图片总数（上传成功 + 上传失败 + 识别异常）。", stats.Total, ui.PageTheme().Foreground, nil)
			renderStatCard("上传成功", "识别出二维码或条码，且成功上传至远程接口的图片数量。", stats.Success, ui.PageTheme().Success, func() {
				m.openDashboardDir(m.deps.Config.Listen.BackPath, "上传成功目录", true)
			})
			renderStatCard("上传失败", "已识别出编码，但远程接口上传失败的图片数量（可在下方记录中重试）。", stats.Failed, ui.PageTheme().Danger, func() {
				m.openDashboardDir(service.ArchiveDir(m.deps.Config.Listen.BackPath, service.StatusFailed), "上传失败目录", true)
			})
			renderStatCard("识别异常", "图片读取失败、解析异常或未识别到二维码与条码的图片数量。", stats.Error, ui.PageTheme().Danger, func() {
				m.openDashboardDir(service.ArchiveDir(m.deps.Config.Listen.BackPath, service.StatusError), "识别异常目录", true)
			})
			renderStatCard("队列待处理", "已进入内存处理队列、等待或正在被 Worker 识别上传的图片数量。", stats.InQueue, ui.PageTheme().Foreground, nil)
			renderStatCard("目录剩余", "当前监听目录中剩余的、符合允许扩展名的待处理图片文件数量。", dirRemaining, ui.PageTheme().Foreground, func() {
				m.openDashboardDir(m.deps.Config.Listen.ReadPath, "监听目录", false)
			})
		})

		// Section 2: Recent task records
		filteredRecords := m.recordsCache.filtered
		totalRecords := m.recordsCache.allCount
		pageRecords, currentPage, _ := paginateSlice(filteredRecords, m.recordsPager.Page, m.recordsPager.PageSize)
		m.recordsPager.Page = currentPage

		settingSectionWithTooltip(
			m.recordsCache.title,
			"最近处理记录说明",
			"仅在内存中保留最近 500 条处理记录，超出后自动淘汰最早记录，且不落盘存储（重启程序后清空）；完整处理日志已同步写入本地日志目录。",
			"支持按处理状态筛选与分页浏览，展示处理结果明细",
			func() {
				if settingChoiceRow(
					settingRowMeta{
						Title:       "处理状态筛选",
						Description: "按处理结果筛选最近处理记录，支持自定义每页展示条数。",
					},
					&m.recordStatusFilter,
					dashboardRecordFilters,
					dashboardRecordFilterLabel,
				) {
					m.recordsPager.Page = 1
				}
			},
			func() {
				if len(filteredRecords) == 0 {
					emptyMsg := "暂无处理记录，启动监控并向监听目录投放图片后将在此实时显示。"
					if totalRecords > 0 {
						emptyMsg = "当前筛选条件下暂无处理记录。"
					}
					ui.Row().FillWidth().PadX(settingRowPadX).PadY(18).Children(func() {
						ui.Text(emptyMsg).FontSize(settingDescFontSize).Muted()
					})
					return
				}
				ui.Column().FillWidth().Children(func() {
					first := true
					ui.Each(pageRecords, func(r service.TaskRecord) string { return r.ID }, func(r service.TaskRecord) {
						if !first {
							ui.Divider()
						}
						first = false
						m.renderRecordRow(r)
					})
					ui.Divider()
					renderPaginationFooter("最近处理记录分页", &m.recordsPager, len(filteredRecords))
				})
			},
		)
	})
}

func (m *Model) renderUploadStatusRow() {
	testBusy, testHasRes, testOK, testMsg := m.snapshotUploadTestState()
	hasURL := m.deps.Config != nil && strings.TrimSpace(m.deps.Config.Listen.EffectiveUploadURL()) != ""

	settingRow(
		settingRowMeta{
			Title:       "上传接口状态",
			Description: "检测远程上传接口连通性并实时反馈可用状态",
		},
		func() {
			theme := ui.PageTheme()
			switch {
			case !hasURL:
				ui.Badge("未配置").Secondary()
			case testBusy:
				ui.Badge("检测中...").Secondary()
			case testHasRes && testOK:
				ui.Badge("接口可用").Success()
			case testHasRes && !testOK:
				ui.Badge("连接异常").Danger()
			default:
				ui.Badge("未检测").Secondary()
			}

			if testHasRes && testMsg != "" && !testBusy {
				msgColor := theme.Success
				if !testOK {
					msgColor = theme.Danger
				}
				ui.Wrap(testMsg).FontSize(settingDescFontSize).Color(msgColor).MaxWidth(300).TextEnd()
			}

			testLabel := "测试"
			if testBusy {
				testLabel = "测试中..."
			}
			if ui.Button(testLabel).Outline().Small().Disabled(testBusy).Clicked() {
				m.triggerUploadURLTest()
			}
			if ui.Button("配置接口").Outline().Small().Clicked() {
				m.activeTab = TabSettings
				m.settings.activeCategory = settingsCatListen
				m.settings.searchQuery = ""
			}
		},
	)
}

func (m *Model) engineSummaryText() string {
	qrMsg := "未加载"
	if m.deps.Pipeline != nil && m.deps.Pipeline.QR() != nil {
		qrMsg = m.deps.Pipeline.QR().StatusMessage()
	}
	return fmt.Sprintf("识别引擎: %s | 轮询间隔: %dms", qrMsg, m.deps.Config.Listen.PollIntervalMS)
}

func (m *Model) listenDirRemainingCount() int64 {
	if m.deps.Config == nil {
		return 0
	}
	dir := strings.TrimSpace(m.deps.Config.Listen.ReadPath)
	if dir == "" {
		m.dirCount.mu.Lock()
		m.dirCount.dir = ""
		m.dirCount.extKey = ""
		m.dirCount.count = 0
		m.dirCount.lastChecked = time.Now()
		m.dirCount.mu.Unlock()
		return 0
	}
	exts := append([]string(nil), m.deps.Config.Listen.AllowedExtensions...)
	extKey := strings.Join(exts, ",")

	m.dirCount.mu.Lock()
	count := m.dirCount.count
	needRefresh := !m.dirCount.busy && (m.dirCount.dir != dir || m.dirCount.extKey != extKey || time.Since(m.dirCount.lastChecked) >= 500*time.Millisecond)
	if m.dirCount.dir != dir || m.dirCount.extKey != extKey {
		count = 0
	}
	if needRefresh {
		m.dirCount.busy = true
	}
	m.dirCount.mu.Unlock()

	if needRefresh {
		invalidate := m.deps.OnInvalidate
		go func() {
			n := watcher.CountMatchingFiles(dir, exts)
			m.dirCount.mu.Lock()
			changed := m.dirCount.count != n || m.dirCount.dir != dir || m.dirCount.extKey != extKey
			m.dirCount.dir = dir
			m.dirCount.extKey = extKey
			m.dirCount.count = n
			m.dirCount.lastChecked = time.Now()
			m.dirCount.busy = false
			m.dirCount.mu.Unlock()
			if changed && invalidate != nil {
				invalidate()
			}
		}()
	}
	return count
}

func (m *Model) openDashboardDir(targetDir, label string, ensureDir bool) {
	if m.deps.Platform == nil {
		return
	}
	dir := strings.TrimSpace(targetDir)
	if ensureDir && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			m.setBanner("打开"+label+"失败: "+err.Error(), true)
			return
		}
	}
	if err := m.deps.Platform.OpenFolder(dir); err != nil {
		m.setBanner("打开"+label+"失败: "+err.Error(), true)
	}
}

func renderStatCard(label, tooltip string, value int64, accent ui.Color, onClick func()) {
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
			ui.Row().Items(ui.Center).Gap(4).Children(func() {
				ui.Text(label).FontSize(settingDescFontSize).Muted()
				if tooltip != "" {
					ui.Icon(settingHelpIcon).
						Size(13, 13).
						Muted().
						HitWith(ui.ID(), label+"说明", gfx.HitOptions{SkipFocus: true}).
						HitOutset(4, 4, 4, 4).
						Hover(ui.Look{}.Color(theme.Foreground)).
						Tooltip(tooltip).
						TooltipOn(ui.TooltipBottom)
				}
			})
			if onClick != nil {
				btn := ui.ButtonBase("打开" + label + "目录").
					Radius(theme.Metrics.RadiusControl).
					Hover(ui.Look{}.Opacity(0.9)).
					Pressed(ui.Look{}.Opacity(0.72)).
					Focus(ui.Look{}.Ring(3, theme.Ring)).
					Tooltip("点击打开" + label + "对应文件夹").
					TooltipOn(ui.TooltipBottom)
				if btn.Children(func() {
					ui.Column().Gap(2).Items(ui.Stretch).Children(func() {
						ui.Text(fmt.Sprintf("%d", value)).FontSize(22).Weight(gfx.WeightSemibold).Color(accent)
						ui.Container().
							FillWidth().
							Height(2).
							Radius(1).
							Background(accent).
							Opacity(0.55).
							StateFrom(btn).
							Hover(ui.Look{}.Opacity(1)).
							Focus(ui.Look{}.Opacity(1))
					})
				}).Clicked() {
					onClick()
				}
			} else {
				ui.Text(fmt.Sprintf("%d", value)).FontSize(22).Weight(gfx.WeightSemibold).Color(accent)
			}
		})
}

func (m *Model) renderRecordRow(r service.TaskRecord) {
	ui.Row().FillWidth().PadX(settingRowPadX).PadY(12).Items(ui.Center).Gap(12).Children(func() {
		switch r.Status {
		case service.StatusSuccess:
			renderSuccessPill("成功")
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
	})
}
