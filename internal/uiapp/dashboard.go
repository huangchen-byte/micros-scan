package uiapp

import (
	"fmt"
	"strings"
	"time"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"micros-scan/internal/service"
)

type dashboardRecordsCache struct {
	versionedListCache[service.TaskRecord, string]
	allCount   int
	matchCount int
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

func (m *Model) updateDashboardRecordsCache(records []service.TaskRecord, version uint64, versioned bool) {
	filtered := m.recordsCache.items[:0]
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
	title := m.recordsCache.title
	if title == "" ||
		m.recordsCache.allCount != allCount ||
		m.recordsCache.matchCount != matchCount ||
		m.recordsCache.key != m.recordStatusFilter {
		if m.recordStatusFilter != "" {
			title = fmt.Sprintf("最近处理记录 (%d / %d)", matchCount, allCount)
		} else {
			title = fmt.Sprintf("最近处理记录 (%d)", allCount)
		}
	}
	m.recordsCache.Store(version, m.recordStatusFilter, filtered, title)
	m.recordsCache.ready = versioned
	m.recordsCache.allCount = allCount
	m.recordsCache.matchCount = matchCount
}

func (m *Model) renderDashboard() {
	cfg := m.activeConfig()
	theme := ui.PageTheme()
	var stats service.Stats
	running := false
	if m.deps.Manager != nil {
		running = m.deps.Manager.Running()
		ver, st := m.deps.Manager.RecordsVersion()
		stats = st
		if !m.recordsCache.IsValid(ver, m.recordStatusFilter) {
			records, snapStats := m.deps.Manager.Snapshot()
			stats = snapStats
			m.updateDashboardRecordsCache(records, ver, true)
		}
	} else {
		m.updateDashboardRecordsCache(nil, 0, false)
	}

	missing := m.missingRequiredMonitorFields()
	readPath := ""
	backPath := ""
	pollMS, concurrency, queueSize := 0, 0, 0
	if cfg != nil {
		readPath = strings.TrimSpace(cfg.Listen.ReadPath)
		backPath = strings.TrimSpace(cfg.Listen.BackPath)
		pollMS = cfg.Listen.PollIntervalMS
		concurrency = cfg.Worker.Concurrency
		queueSize = cfg.Worker.QueueSize
	}

	ui.Column().FillWidth().Gap(settingSectionGap).Children(func() {
		// Non-blocking inline setup guidance when required monitor fields are missing
		if len(missing) > 0 {
			warnBg, warnFg, warnIcon := statusPillPalette(*theme, pillWarning)
			warnBorder := warnFg
			warnBorder.Alpha *= 0.25
			ui.Row().
				FillWidth().
				PadX(16).
				PadY(10).
				Gap(10).
				Items(ui.Center).
				Background(warnBg).
				Border(1, warnBorder).
				Radius(theme.Metrics.RadiusSurface).
				Children(func() {
					if warnIcon != nil {
						ui.Icon(*warnIcon).Size(15, 15).Color(warnFg).Shrink(0)
					}
					ui.Wrap("启动监控前需补全：" + strings.Join(missing, "、")).
						FontSize(settingDescFontSize + 1).
						Weight(gfx.WeightMedium).
						Color(warnFg).
						Grow(1).
						Basis(0)
					if tintButton("前往配置", false) {
						m.activeTab = TabSettings
						m.settings.activeCategory = settingsCatListen
						m.settings.searchQuery = ""
					}
				})
		}

		// Summary bar with the single primary monitor action button
		summary := fmt.Sprintf("轮询 %dms · %d Worker · 队列 %d", pollMS, concurrency, queueSize)
		ui.Row().FillWidth().Items(ui.Center).Gap(12).PadX(2).Children(func() {
			ui.Row().Grow(1).Basis(0).Items(ui.Center).Gap(10).Children(func() {
				ui.Text("监控台").FontSize(settingSectionTitleSz).Weight(gfx.WeightSemibold)
				ui.Text(summary).FontSize(settingDescFontSize).Muted().Ellipsis()
			})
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
		})

		// 6-metric stat grid (6 columns on >=920px, symmetric 3x2 on 760px narrow windows)
		dirRemaining := m.listenDirRemainingCount()
		statGridMin := float32(148)
		if viewportW := base.CurrentFrame().GetBounds().Width; viewportW > 0 && viewportW < 920 {
			statGridMin = 200
		}
		ui.Grid(statGridMin).FillWidth().Gap(10).Children(func() {
			renderStatCard("总处理", "本次运行期间已处理完成的图片总数（上传成功 + 上传失败 + 识别异常）。", stats.Total, theme.Foreground, nil)
			renderStatCard("上传成功", "识别出二维码或条码，且成功上传至远程接口的图片数量。", stats.Success, theme.Success, func() {
				m.openArchiveDir(service.StatusSuccess, "上传成功目录")
			})
			renderStatCard("上传失败", "已识别出编码，但远程接口上传失败的图片数量（原图已归档至备份目录 upload_error 子目录）。", stats.Failed, theme.Warning, func() {
				m.openArchiveDir(service.StatusFailed, "上传失败目录")
			})
			renderStatCard("识别异常", "图片读取失败、解析异常或未识别到二维码与条码的图片数量。", stats.Error, theme.Danger, func() {
				m.openArchiveDir(service.StatusError, "识别异常目录")
			})
			renderStatCard("队列待处理", "已进入内存处理队列、等待或正在被 Worker 识别上传的图片数量。", stats.InQueue, theme.Foreground, nil)
			renderStatCard("目录剩余", "当前监听目录中剩余的、符合允许扩展名的待处理图片文件数量。", dirRemaining, theme.Foreground, func() {
				m.openDashboardDir(readPath, "监听目录")
			})
		})

		// Section 1: Runtime directories & upload endpoint
		settingSectionWithExtra(
			"运行目录与接口",
			"",
			func() {
				ui.Text("点击「复制」提取路径，或「打开目录」定位文件夹").FontSize(settingDescFontSize).Muted()
			},
			func() {
				opts := settingPathOptions{
					ButtonText:    "打开目录",
					HitLabel:      "打开监听目录",
					EmptyText:     "未配置",
					AllowCopy:     true,
					UseTintButton: true,
					OnPick: func() {
						if err := m.deps.Platform.OpenFolder(readPath); err != nil {
							m.setBanner("打开监听目录失败: "+err.Error(), true)
						}
					},
					OnCopy: func(path string) {
						m.copyPathToClipboard(path, "监听目录")
					},
				}
				if readPath == "" {
					opts.ButtonText = "配置监听目录"
					opts.HitLabel = "配置监听目录"
					opts.OnPick = func() {
						m.activeTab = TabSettings
						m.settings.activeCategory = settingsCatListen
						m.settings.searchQuery = ""
					}
				}
				settingPathRow(
					settingRowMeta{
						Title:       "监听目录",
						Description: "扫描仪落盘图片的监控路径",
					},
					readPath,
					opts,
				)
			},
			func() {
				settingPathRow(
					settingRowMeta{
						Title:       "备份目录",
						Description: "处理后按结果加前缀归档的路径",
					},
					backPath,
					settingPathOptions{
						ButtonText: "打开目录",
						HitLabel:   "打开备份目录",
						EmptyText:  "未设置（直接删除原文件）",
						Disabled:   backPath == "",
						AllowCopy:  true,
						OnPick: func() {
							if err := m.deps.Platform.OpenFolder(backPath); err != nil {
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

		// Section 2: Recent task records
		filteredRecords := m.recordsCache.items
		totalRecords := m.recordsCache.allCount
		pageRecords, currentPage, _ := paginateSlice(filteredRecords, m.recordsPager.Page, m.recordsPager.PageSize)
		m.recordsPager.Page = currentPage

		settingSectionWithExtra(
			m.recordsCache.title,
			"",
			func() {
				if ui.Choice(&m.recordStatusFilter, dashboardRecordFilters, dashboardRecordFilterLabel).Changed() {
					m.recordsPager.Page = 1
				}
			},
			func() {
				if len(filteredRecords) == 0 {
					ui.Row().FillWidth().PadX(settingRowPadX).PadY(18).Items(ui.Center).Gap(12).Children(func() {
						if totalRecords == 0 {
							ui.Text("暂无处理记录，启动监控并向监听目录投放图片后将在此实时显示。").FontSize(settingDescFontSize).Muted().Grow(1).Basis(0)
							if len(missing) > 0 {
								if tintButton("配置监听与接口", false) {
									m.activeTab = TabSettings
									m.settings.activeCategory = settingsCatListen
									m.settings.searchQuery = ""
								}
							}
						} else {
							ui.Text("当前筛选条件下暂无处理记录。").FontSize(settingDescFontSize).Muted().Grow(1).Basis(0)
							if softButton("显示全部", "显示全部", false) {
								m.recordStatusFilter = ""
								m.recordsPager.Page = 1
							}
						}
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
					renderPaginationFooter(
						"最近处理记录分页",
						&m.recordsPager,
						len(filteredRecords),
						fmt.Sprintf("内存保留最近 500 条 · 当前共 %d 条", len(filteredRecords)),
					)
				})
			},
		)
	})
}

func (m *Model) renderUploadStatusRow() {
	cfg := m.activeConfig()
	testBusy, testHasRes, testOK, testMsg := m.snapshotUploadTestState()
	uploadURL := ""
	if cfg != nil {
		uploadURL = strings.TrimSpace(cfg.Listen.EffectiveUploadURL())
	}
	hasURL := uploadURL != ""
	desc := uploadURL
	if !hasURL {
		desc = "未配置远程上传地址"
	}

	settingRow(
		settingRowMeta{
			Title:       "上传接口状态",
			Description: desc,
		},
		func() {
			theme := ui.PageTheme()
			switch {
			case !hasURL:
				statusPill(pillMuted, "未配置")
			case testBusy:
				statusPill(pillWarning, "检测中...")
			case testHasRes && testOK:
				statusPill(pillSuccess, "接口可用")
			case testHasRes && !testOK:
				statusPill(pillDanger, "连接异常")
			default:
				statusPill(pillMuted, "未检测")
			}

			if testHasRes && testMsg != "" && !testBusy {
				msgColor := theme.Success
				if !testOK {
					msgColor = theme.Danger
				}
				ui.Wrap(testMsg).FontSize(settingDescFontSize).Color(msgColor).MaxWidth(260).TextEnd()
			}

			testLabel := "测试连接"
			if testBusy {
				testLabel = "检测中..."
			}
			if softButton(testLabel, "测试连接", testBusy) {
				m.triggerUploadURLTest()
			}
			if tintButton("配置接口", false) {
				m.activeTab = TabSettings
				m.settings.activeCategory = settingsCatListen
				m.settings.searchQuery = ""
			}
		},
	)
}

func (m *Model) listenDirRemainingCount() int64 {
	mgr := m.deps.Manager
	cfg := m.activeConfig()
	if mgr == nil || cfg == nil {
		return 0
	}
	dir := strings.TrimSpace(cfg.Listen.ReadPath)
	if dir == "" {
		m.dirCount.mu.Lock()
		m.dirCount.dir = ""
		m.dirCount.extKey = ""
		m.dirCount.count = 0
		m.dirCount.lastChecked = time.Now()
		m.dirCount.mu.Unlock()
		return 0
	}
	extKey := strings.Join(cfg.Listen.AllowedExtensions, ",")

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
			n := mgr.PendingFileCount()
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

func (m *Model) openArchiveDir(status service.TaskStatus, label string) {
	if m.deps.Platform == nil || m.deps.Manager == nil {
		return
	}
	dir, err := m.deps.Manager.EnsureArchiveDir(status)
	if err != nil {
		m.setBanner("打开"+label+"失败: "+err.Error(), true)
		return
	}
	if err := m.deps.Platform.OpenFolder(dir); err != nil {
		m.setBanner("打开"+label+"失败: "+err.Error(), true)
	}
}

func (m *Model) openDashboardDir(targetDir, label string) {
	if m.deps.Platform == nil {
		return
	}
	if err := m.deps.Platform.OpenFolder(strings.TrimSpace(targetDir)); err != nil {
		m.setBanner("打开"+label+"失败: "+err.Error(), true)
	}
}

func renderStatCard(label, tooltip string, value int64, accent ui.Color, onClick func()) {
	theme := ui.PageTheme()
	rim := theme.Foreground
	rim.Alpha *= 0.12

	cardContent := func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
			ui.Text(label).FontSize(settingDescFontSize).Muted()
			ui.Spacer()
			if onClick != nil {
				ui.Icon(iconExternalUpRight).Size(13, 13).Color(theme.MutedForeground).Opacity(0.55).Shrink(0)
			}
		})
		ui.Text(fmt.Sprintf("%d", value)).FontSize(22).Weight(gfx.WeightSemibold).Color(accent)
	}

	if onClick != nil {
		tip := tooltip
		if tip != "" {
			tip += "\n点击打开" + label + "对应文件夹"
		} else {
			tip = "点击打开" + label + "对应文件夹"
		}
		if ui.ButtonBase("打开"+label+"目录").
			FillWidth().
			PadX(16).
			PadY(12).
			Background(theme.Card).
			Border(1, rim).
			Radius(theme.Metrics.RadiusSurface).
			Shadow(gfx.ShadowXS).
			Focus(ui.Look{}.Ring(3, theme.Ring)).
			Tooltip(tip).
			TooltipOn(ui.TooltipBottom).
			Children(func() {
				ui.Column().FillWidth().Gap(6).Children(cardContent)
			}).Clicked() {
			onClick()
		}
		return
	}

	ui.Column().
		FillWidth().
		PadX(16).
		PadY(12).
		Gap(6).
		Background(theme.Card).
		Border(1, rim).
		Radius(theme.Metrics.RadiusSurface).
		Shadow(gfx.ShadowXS).
		HitWith(ui.ID(), label+"说明", gfx.HitOptions{SkipFocus: true}).
		Tooltip(tooltip).
		TooltipOn(ui.TooltipBottom).
		Children(cardContent)
}

func (m *Model) renderRecordRow(r service.TaskRecord) {
	theme := ui.PageTheme()
	expanded := m.expandedRecords[r.ID]

	kind := pillDanger
	statusLabel := "识别异常"
	switch r.Status {
	case service.StatusSuccess:
		kind = pillSuccess
		statusLabel = "上传成功"
	case service.StatusFailed:
		kind = pillWarning
		statusLabel = "上传失败"
	}

	tsShort := r.Timestamp.Format("15:04:05")
	durationText := fmt.Sprintf("%dms", r.DurationMS)
	engineText := ""
	if r.RecognizedCode != "" || strings.TrimSpace(r.Engine) != "" {
		engineText = formatEngineDisplay(r.Engine)
	}

	tipLines := []string{
		fmt.Sprintf("%s  |  %s  |  %s", tsShort, r.FileName, durationText),
	}
	tipMeta := fmt.Sprintf("TID:%s", r.TraceID)
	if r.RecognizedCode != "" {
		tipMeta += fmt.Sprintf(" | 结果: %s (%s)", r.RecognizedCode, engineText)
	}
	if r.ErrorMsg != "" {
		tipMeta += " | " + r.ErrorMsg
	}
	tipLines = append(tipLines, tipMeta)
	fullTooltip := strings.Join(tipLines, "\n")

	engineDisplay := engineText
	if engineDisplay == "" {
		engineDisplay = "自动识别"
	}
	detailLines := []string{
		fmt.Sprintf("TID: %s  ·  方式: %s  ·  耗时: %s  ·  %s", r.TraceID, engineDisplay, durationText, r.Timestamp.Format("2006-01-02 15:04:05")),
	}
	if r.RecognizedCode != "" {
		detailLines = append(detailLines, "识别结果: "+r.RecognizedCode)
	}
	if r.ErrorMsg != "" {
		detailLines = append(detailLines, "错误: "+r.ErrorMsg)
	}
	if r.ArchivePath != "" {
		detailLines = append(detailLines, "归档: "+r.ArchivePath)
	}
	detailText := strings.Join(detailLines, "\n")

	chevron := iconChevronRight
	if expanded {
		chevron = settingChevronDownIcon
	}

	rowBtn := ui.ButtonBase("处理记录:" + r.ID).
		FillWidth().
		PadX(settingRowPadX).
		PadY(11).
		Focus(ui.Look{}.Ring(3, theme.Ring)).
		Tooltip(fullTooltip).
		TooltipOn(ui.TooltipBottom).
		Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
				ui.Icon(chevron).Size(14, 14).Muted().Shrink(0)
				statusPill(kind, statusLabel)
				engineTypePill(r.Engine)
				ui.Text(tsShort).FontSize(settingDescFontSize).Muted().Shrink(0)
				ui.Text(r.FileName).FontSize(13).Weight(gfx.WeightMedium).Grow(1).Basis(0).Ellipsis()
				ui.Text(durationText).FontSize(settingDescFontSize).Muted().Shrink(0)
			})
		})
	if rowBtn.Clicked() {
		if m.expandedRecords == nil {
			m.expandedRecords = make(map[string]bool)
		}
		expanded = !expanded
		if expanded {
			m.expandedRecords[r.ID] = true
		} else {
			delete(m.expandedRecords, r.ID)
		}
	}

	smoothReveal(rowBtn, expanded, func() {
		ui.Column().FillWidth().PadLeft(44).PadRight(settingRowPadX).PadBottom(12).Children(func() {
			detailCodeBox(
				&m.recordDetailSel,
				detailText,
				r.Status == service.StatusError,
				"复制完整记录",
				"复制记录:"+r.ID,
				func() {
					m.copyPathToClipboard(detailText, "记录详情")
				},
			)
		})
	})
}
