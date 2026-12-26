package uiapp

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/inputnumber"

	"micros-scan/internal/recognizer"
)

type debugMode string

const (
	debugModePipeline debugMode = "pipeline"
	debugModeQRSingle debugMode = "qr_single"
	debugModeQRDedup  debugMode = "qr_dedup"
	debugModeQRRegion debugMode = "qr_region"
	debugModeBarcode  debugMode = "barcode"
)

type debugState struct {
	imagePath         string
	mode              debugMode
	cropX             float64
	cropY             float64
	cropWidth         float64
	cropHeight        float64
	outputText        string
	lastErr           string
	httpEndpointsOpen bool
	resultSelection   ui.TextSelectionState

	// Retained Viva inputnumber controls (must not be copied after first paint).
	numCropX      *inputnumber.InputNumber
	numCropY      *inputnumber.InputNumber
	numCropWidth  *inputnumber.InputNumber
	numCropHeight *inputnumber.InputNumber
}

func (d *debugState) initControls() {
	if d.numCropX != nil {
		return
	}
	d.numCropX = newIntStepper("裁剪 X", 0, 10000, 10)
	d.numCropY = newIntStepper("裁剪 Y", 0, 10000, 10)
	d.numCropWidth = newIntStepper("裁剪宽度", 0, 10000, 10)
	d.numCropHeight = newIntStepper("裁剪高度", 0, 10000, 10)
}

var debugModes = []debugMode{
	debugModePipeline,
	debugModeQRSingle,
	debugModeQRDedup,
	debugModeQRRegion,
	debugModeBarcode,
}

var debugHTTPEndpoints = []string{
	"GET /scan/qrcode",
	"POST /decode",
	"POST /decodeFromImage",
	"POST /decodeAll",
	"POST /decodeWithPoints",
	"POST /decodeAllWithPoints",
	"POST /decodeFromImageWithPoints",
	"POST /deduplicate",
}

func debugModeLabel(dm debugMode) string {
	switch dm {
	case debugModePipeline:
		return "自动识别（二维码优先，条码兜底）"
	case debugModeQRSingle:
		return "二维码单码识别（含位置坐标）"
	case debugModeQRDedup:
		return "二维码多码识别并去重"
	case debugModeQRRegion:
		return "二维码区域裁剪多码识别"
	case debugModeBarcode:
		return "一维条码区域识别"
	default:
		return string(dm)
	}
}

func (m *Model) renderDebugView() {
	m.debug.initControls()
	theme := ui.PageTheme()
	rim := theme.Foreground
	rim.Alpha *= 0.12

	pickDebugImage := func() {
		if m.dialogBusy {
			return
		}
		ui.After(func() {
			if m.dialogBusy {
				return
			}
			m.dialogBusy = true
			defer func() { m.dialogBusy = false }()
			path, err := m.deps.Platform.PickImageFile("选择调试图片")
			if err != nil {
				if err != app.ErrCanceled {
					m.setBanner("选择图片失败: "+err.Error(), true)
				}
			} else {
				m.debug.imagePath = path
			}
		})
	}

	ui.Column().FillWidth().Gap(settingSectionGap).Children(func() {
		// Section 1: Compact local HTTP debug service bar
		httpCfg := m.activeConfig().HTTP
		httpRunning := m.deps.HTTP != nil && m.deps.HTTP.Running()
		httpHost := strings.TrimSpace(httpCfg.Host)
		if httpHost == "" {
			httpHost = "127.0.0.1"
		}
		ctxPath := strings.TrimSpace(httpCfg.ContextPath)
		if ctxPath == "" {
			ctxPath = "/scan-config"
		}
		httpAddr := fmt.Sprintf("http://%s:%d%s", httpHost, httpCfg.Port, ctxPath)
		if httpRunning && m.deps.HTTP.Addr() != "" {
			httpAddr = m.deps.HTTP.Addr()
		}
		dotColor := theme.MutedForeground
		if httpRunning {
			dotColor = theme.Success
		}

		ui.Column().
			FillWidth().
			Background(theme.Card).
			Border(1, rim).
			Radius(theme.Metrics.RadiusSurface).
			Shadow(gfx.ShadowXS).
			Children(func() {
				header := ui.Flow().
					FillWidth().
					PadX(settingRowPadX).
					PadY(12).
					Items(ui.Center).
					Gap(12).
					Children(func() {
						ui.Row().Grow(1).Basis(0).MinWidth(260).Items(ui.Center).Gap(8).Children(func() {
							ui.Container().Width(8).Height(8).Radius(4).Background(dotColor).Shrink(0)
							ui.Text("本地 HTTP 调试服务").FontSize(settingTitleFontSize).Weight(gfx.WeightSemibold).Shrink(0)
							ui.Text(httpAddr).Mono().FontSize(settingDescFontSize).Muted().Ellipsis()
							if softIconButton("复制", "复制调试地址", settingCopyIcon, false) {
								m.copyPathToClipboard(httpAddr, "调试地址")
							}
						})
						ui.Row().Shrink(0).Items(ui.Center).Gap(8).Children(func() {
							epLabel := "接口速查"
							if m.debug.httpEndpointsOpen {
								epLabel = "收起接口"
							}
							if ui.Button(epLabel).Ghost().Small().Clicked() {
								m.debug.httpEndpointsOpen = !m.debug.httpEndpointsOpen
							}
							if httpRunning {
								if ui.Button("停止 HTTP 服务").Danger().Small().Clicked() {
									if err := m.deps.HTTP.Stop(context.Background()); err != nil {
										m.setBanner("停止 HTTP 服务失败: "+err.Error(), true)
									} else {
										m.clearErrorBanner()
									}
								}
							} else {
								if softButton("启动 HTTP 服务", "启动 HTTP 服务", false) {
									if m.deps.HTTP == nil {
										m.setBanner("HTTP 调试服务未初始化", true)
									} else if err := m.deps.HTTP.Start(httpCfg); err != nil {
										m.setBanner("启动 HTTP 服务失败: "+err.Error(), true)
									} else {
										m.clearErrorBanner()
									}
								}
							}
						})
					})

				smoothReveal(header, m.debug.httpEndpointsOpen, func() {
					ui.Divider()
					ui.Flow().FillWidth().PadX(settingRowPadX).PadY(12).Gap(8).Children(func() {
						tagRim := theme.Foreground
						tagRim.Alpha *= 0.08
						for _, ep := range debugHTTPEndpoints {
							ui.Row().
								PadX(8).
								PadY(4).
								Radius(6).
								Background(theme.CardElevated).
								Border(1, tagRim).
								Items(ui.Center).
								Shrink(0).
								Children(func() {
									ui.Text(ep).Mono().FontSize(11).Muted()
								})
						}
					})
				})
			})

		// Section 2: Single-image recognition workbench
		debugRows := []func(){
			func() {
				settingBlockRow(
					settingRowMeta{
						Title: "调试图片",
					},
					func() {
						if strings.TrimSpace(m.debug.imagePath) == "" {
							btn := ui.ButtonBase("选择图片").
								FillWidth().
								MinHeight(74).
								PadX(16).
								PadY(12).
								Radius(10).
								Border(1, rim).
								Dashed().
								Items(ui.Center).
								Justify(ui.Center).
								Disabled(m.dialogBusy).
								Focus(ui.Look{}.Ring(3, theme.Ring))
							if btn.Children(func() {
								ui.Column().Items(ui.Center).Gap(4).Children(func() {
									ui.Text("+").FontSize(20).Weight(gfx.WeightMedium).Muted()
									ui.Text("选择调试图片（JPG / PNG / BMP / TIF）").FontSize(settingDescFontSize).Muted()
								})
							}).Clicked() {
								pickDebugImage()
							}
							return
						}

						ui.Row().
							FillWidth().
							PadX(12).
							PadY(10).
							Radius(10).
							Background(theme.CardElevated).
							Border(1, rim).
							Items(ui.Center).
							Gap(10).
							Children(func() {
								ui.Text(filepath.Base(m.debug.imagePath)).
									FontSize(13).
									Weight(gfx.WeightMedium).
									Grow(1).
									Basis(0).
									Ellipsis().
									HitWith(ui.ID(), "已选调试图片", gfx.HitOptions{SkipFocus: true}).
									Tooltip(m.debug.imagePath)
								if softButton("更换", "选择图片", m.dialogBusy) {
									pickDebugImage()
								}
								if ui.Button("移除").Ghost().Small().Clicked() {
									m.debug.imagePath = ""
								}
							})
					},
				)
			},
			func() {
				settingSelectRow(
					settingRowMeta{
						Title:       "识别模式",
						Description: "选择自动识别、二维码专项识别或一维条码区域识别。",
					},
					&m.debug.mode,
					debugModes,
					debugModeLabel,
					300,
				)
			},
		}

		if m.debug.mode == debugModeQRRegion || m.debug.mode == debugModeBarcode {
			debugRows = append(debugRows, func() {
				settingBlockRow(
					settingRowMeta{
						Title:       "裁剪区域 (px)",
						Description: "识别区域左上角坐标 (X, Y) 与宽高（宽度/高度为 0 表示使用完整尺寸，默认 600×650 px）。",
					},
					func() {
						ui.Grid(240).FillWidth().Gap(10).Children(func() {
							ui.Row().Items(ui.Center).Gap(8).Children(func() {
								ui.Text("起点 X").FontSize(12).Muted().Width(42)
								m.debug.numCropX.View("裁剪起点 X (px)", &m.debug.cropX).Width(settingNumberWidth)
							})
							ui.Row().Items(ui.Center).Gap(8).Children(func() {
								ui.Text("起点 Y").FontSize(12).Muted().Width(42)
								m.debug.numCropY.View("裁剪起点 Y (px)", &m.debug.cropY).Width(settingNumberWidth)
							})
							ui.Row().Items(ui.Center).Gap(8).Children(func() {
								ui.Text("宽度").FontSize(12).Muted().Width(42)
								m.debug.numCropWidth.View("裁剪宽度 (px)", &m.debug.cropWidth).Width(settingNumberWidth)
							})
							ui.Row().Items(ui.Center).Gap(8).Children(func() {
								ui.Text("高度").FontSize(12).Muted().Width(42)
								m.debug.numCropHeight.View("裁剪高度 (px)", &m.debug.cropHeight).Width(settingNumberWidth)
							})
						})
					},
				)
			})
		}

		debugRows = append(debugRows, func() {
			settingBlockRow(
				settingRowMeta{
					Title:       "识别结果",
					Description: "展示识别方式、上传结果、角点坐标与耗时",
				},
				func() {
					isErr := m.debug.lastErr != ""
					hasResult := isErr || m.debug.outputText != ""
					text := "选择图片后点击右上角「开始识别」。"
					copyLabel := ""
					if isErr {
						text = "错误: " + m.debug.lastErr
						copyLabel = "复制结果"
					} else if m.debug.outputText != "" {
						text = m.debug.outputText
						copyLabel = "复制结果"
					}
					var onCopy func()
					if hasResult {
						onCopy = func() {
							m.copyPathToClipboard(text, "识别结果")
						}
					}
					detailCodeBox(&m.debug.resultSelection, text, isErr, copyLabel, "复制识别结果", onCopy)
				},
			)
		})

		settingSectionWithExtra(
			"单图识别调试",
			"仅在内存解码，不修改原文件",
			func() {
				if ui.Button("开始识别").Primary().Clicked() {
					m.runDebugRecognize()
				}
			},
			debugRows...,
		)
	})
}

func (m *Model) runDebugRecognize() {
	m.debug.lastErr = ""
	m.debug.outputText = ""

	p := strings.TrimSpace(m.debug.imagePath)
	if p == "" {
		m.debug.lastErr = "请先选择图片"
		return
	}
	img, err := recognizer.DecodeImageFile(p)
	if err != nil {
		m.debug.lastErr = err.Error()
		return
	}
	if m.deps.Pipeline == nil {
		m.debug.lastErr = "识别服务未初始化"
		return
	}

	x := int(math.Round(m.debug.cropX))
	y := int(math.Round(m.debug.cropY))
	w := int(math.Round(m.debug.cropWidth))
	h := int(math.Round(m.debug.cropHeight))

	start := time.Now()
	switch m.debug.mode {
	case debugModePipeline:
		res, err := m.deps.Pipeline.Recognize(img, nil)
		if err != nil {
			m.debug.lastErr = err.Error()
			return
		}
		if res == nil {
			m.debug.outputText = fmt.Sprintf("未识别到二维码或条形码（耗时 %dms）", time.Since(start).Milliseconds())
			return
		}
		m.debug.outputText = fmt.Sprintf("识别方式: %s\n上传结果: %s\n原始内容: %s\n耗时: %dms",
			formatEngineDisplay(res.Source), res.Code, res.RawCode, time.Since(start).Milliseconds())

	case debugModeQRSingle:
		if !m.deps.Pipeline.QRAvailable() {
			m.debug.lastErr = "二维码识别模块未就绪"
			return
		}
		res, err := m.deps.Pipeline.DecodeQRWithPoints(img)
		if err != nil {
			m.debug.lastErr = err.Error()
			return
		}
		if res == nil {
			m.debug.outputText = fmt.Sprintf("未识别到二维码（耗时 %dms）", time.Since(start).Milliseconds())
			return
		}
		m.debug.outputText = fmt.Sprintf("识别方式: 二维码识别\n文本: %s\n角点: %v\n耗时: %dms",
			res.Text, res.Points, time.Since(start).Milliseconds())

	case debugModeQRDedup:
		if !m.deps.Pipeline.QRAvailable() {
			m.debug.lastErr = "二维码识别模块未就绪"
			return
		}
		rawCount, dedup, err := m.deps.Pipeline.DecodeQRDeduplicated(img)
		if err != nil {
			m.debug.lastErr = err.Error()
			return
		}
		var lines []string
		lines = append(lines, fmt.Sprintf("识别方式: 二维码识别\n原始数量: %d，去重后: %d，耗时: %dms", rawCount, len(dedup), time.Since(start).Milliseconds()))
		for i, r := range dedup {
			lines = append(lines, fmt.Sprintf("#%d 文本=%s 角点=%v", i+1, r.Text, r.Points))
		}
		m.debug.outputText = strings.Join(lines, "\n")

	case debugModeQRRegion:
		if !m.deps.Pipeline.QRAvailable() {
			m.debug.lastErr = "二维码识别模块未就绪"
			return
		}
		res, err := m.deps.Pipeline.DecodeQRRegionWithPoints(img, x, y, w, h)
		if err != nil {
			m.debug.lastErr = err.Error()
			return
		}
		var lines []string
		lines = append(lines, fmt.Sprintf("识别方式: 二维码识别\n区域(%d,%d,%d,%d) 识别数量: %d，耗时: %dms", x, y, w, h, len(res), time.Since(start).Milliseconds()))
		for i, r := range res {
			lines = append(lines, fmt.Sprintf("#%d 文本=%s 角点=%v", i+1, r.Text, r.Points))
		}
		m.debug.outputText = strings.Join(lines, "\n")

	case debugModeBarcode:
		if !m.deps.Pipeline.HasBarcode() {
			m.debug.lastErr = "一维条码识别模块未就绪"
			return
		}
		text, err := m.deps.Pipeline.DecodeBarcodeRegion(img, x, y, w, h)
		if err != nil {
			m.debug.lastErr = err.Error()
			return
		}
		if text == "" {
			m.debug.outputText = fmt.Sprintf("未识别到条形码（耗时 %dms）", time.Since(start).Milliseconds())
			return
		}
		m.debug.outputText = fmt.Sprintf("识别方式: 一维条码识别\n条码文本: %s（上传后缀结果: %s_B）\n耗时: %dms",
			text, text, time.Since(start).Milliseconds())
	}
}
