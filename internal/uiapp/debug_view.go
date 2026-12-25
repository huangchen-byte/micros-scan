package uiapp

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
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
	imagePath       string
	mode            debugMode
	cropX           float64
	cropY           float64
	cropWidth       float64
	cropHeight      float64
	outputText      string
	lastErr         string
	resultSelection ui.TextSelectionState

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

func debugModeLabel(dm debugMode) string {
	switch dm {
	case debugModePipeline:
		return "双引擎流水线 (QR 优先 -> 条码兜底)"
	case debugModeQRSingle:
		return "识别引擎单码识别 (带角点)"
	case debugModeQRDedup:
		return "识别引擎多码识别并去重"
	case debugModeQRRegion:
		return "识别引擎区域裁剪多码识别"
	case debugModeBarcode:
		return "ZXing 一维条码区域识别"
	default:
		return string(dm)
	}
}

func (m *Model) renderDebugView() {
	m.debug.initControls()

	ui.Column().FillWidth().Gap(settingSectionGap).Children(func() {
		// Section 1: Local HTTP debug server
		httpCfg := m.activeConfig().HTTP
		httpRunning := m.deps.HTTP != nil && m.deps.HTTP.Running()
		httpDesc := fmt.Sprintf("兼容原 ScanController 接口 (%s/scan/qrcode/*)", httpCfg.ContextPath)
		if httpRunning && m.deps.HTTP.Addr() != "" {
			httpDesc = "当前监听地址: " + m.deps.HTTP.Addr()
		}
		settingSectionWithExtra(
			"本地 HTTP 调试服务",
			httpDesc,
			func() {
				if httpRunning {
					if ui.Button("停止 HTTP 服务").Danger().Clicked() {
						if err := m.deps.HTTP.Stop(context.Background()); err != nil {
							m.setBanner("停止 HTTP 服务失败: "+err.Error(), true)
						} else {
							m.clearErrorBanner()
						}
					}
				} else {
					if ui.Button("启动 HTTP 服务").Primary().Clicked() {
						if m.deps.HTTP == nil {
							m.setBanner("HTTP 调试服务未初始化", true)
						} else if err := m.deps.HTTP.Start(httpCfg); err != nil {
							m.setBanner("启动 HTTP 服务失败: "+err.Error(), true)
						} else {
							m.clearErrorBanner()
						}
					}
				}
			},
			func() {
				ui.Row().FillWidth().PadX(settingRowPadX).PadY(settingRowPadY).Children(func() {
					ui.Wrap("提供 GET /scan/qrcode 与 POST /decode, /decodeFromImage, /decodeAll, /decodeWithPoints, /decodeAllWithPoints, /decodeFromImageWithPoints, /deduplicate").FontSize(settingDescFontSize).Muted()
				})
			},
		)

		// Section 2: Single-image recognition workbench
		debugRows := []func(){
			func() {
				settingPathRow(
					settingRowMeta{
						Title:       "调试图片",
						Description: "选择本地待识别图片文件，仅在内存解码，不修改原文件。",
					},
					m.debug.imagePath,
					settingPathOptions{
						ButtonText: "选择图片",
						EmptyText:  "未选择图片",
						Disabled:   m.dialogBusy,
						AllowClear: true,
						OnPick: func() {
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
						},
						OnClear: func() {
							m.debug.imagePath = ""
						},
					},
				)
			},
			func() {
				settingSelectRow(
					settingRowMeta{
						Title:       "识别模式",
						Description: "选择双引擎流水线、识别引擎专项接口或一维条码区域解码。",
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
						ui.Column().FillWidth().Gap(8).Children(func() {
							ui.Row().FillWidth().Items(ui.Center).Gap(16).Children(func() {
								ui.Row().Grow(1).Basis(0).Items(ui.Center).Gap(8).Children(func() {
									ui.Text("起点 X").FontSize(12).Muted().Width(42)
									m.debug.numCropX.View("裁剪起点 X (px)", &m.debug.cropX).Width(settingNumberWidth)
								})
								ui.Row().Grow(1).Basis(0).Items(ui.Center).Gap(8).Children(func() {
									ui.Text("起点 Y").FontSize(12).Muted().Width(42)
									m.debug.numCropY.View("裁剪起点 Y (px)", &m.debug.cropY).Width(settingNumberWidth)
								})
							})
							ui.Row().FillWidth().Items(ui.Center).Gap(16).Children(func() {
								ui.Row().Grow(1).Basis(0).Items(ui.Center).Gap(8).Children(func() {
									ui.Text("宽度").FontSize(12).Muted().Width(42)
									m.debug.numCropWidth.View("裁剪宽度 (px)", &m.debug.cropWidth).Width(settingNumberWidth)
								})
								ui.Row().Grow(1).Basis(0).Items(ui.Center).Gap(8).Children(func() {
									ui.Text("高度").FontSize(12).Muted().Width(42)
									m.debug.numCropHeight.View("裁剪高度 (px)", &m.debug.cropHeight).Width(settingNumberWidth)
								})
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
					Description: "展示解码来源、上传结果、角点坐标与耗时",
				},
				func() {
					if m.debug.lastErr == "" && m.debug.outputText == "" {
						ui.Text("尚未执行识别测试。").FontSize(settingDescFontSize).Muted()
						return
					}
					ui.TextSelectionArea(&m.debug.resultSelection).FillWidth().Children(func() {
						if m.debug.lastErr != "" {
							ui.Wrap("错误: " + m.debug.lastErr).FontSize(13).Color(ui.PageTheme().Danger)
							return
						}
						ui.Wrap(m.debug.outputText).FontSize(13)
					})
				},
			)
		})

		settingSectionWithExtra(
			"单图识别调试",
			"选择本地图片验证二维码与条码解码效果及角点坐标（仅内存解码，不修改原文件）",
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
		m.debug.lastErr = "识别流水线未初始化"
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
		m.debug.outputText = fmt.Sprintf("来源: %s\n上传结果: %s\n原始内容: %s\n耗时: %dms",
			res.Source, res.Code, res.RawCode, time.Since(start).Milliseconds())

	case debugModeQRSingle:
		if !m.deps.Pipeline.QRAvailable() {
			m.debug.lastErr = "识别引擎未就绪"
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
		m.debug.outputText = fmt.Sprintf("文本: %s\n角点: %v\n耗时: %dms",
			res.Text, res.Points, time.Since(start).Milliseconds())

	case debugModeQRDedup:
		if !m.deps.Pipeline.QRAvailable() {
			m.debug.lastErr = "识别引擎未就绪"
			return
		}
		rawCount, dedup, err := m.deps.Pipeline.DecodeQRDeduplicated(img)
		if err != nil {
			m.debug.lastErr = err.Error()
			return
		}
		var lines []string
		lines = append(lines, fmt.Sprintf("原始数量: %d，去重后: %d，耗时: %dms", rawCount, len(dedup), time.Since(start).Milliseconds()))
		for i, r := range dedup {
			lines = append(lines, fmt.Sprintf("#%d 文本=%s 角点=%v", i+1, r.Text, r.Points))
		}
		m.debug.outputText = strings.Join(lines, "\n")

	case debugModeQRRegion:
		if !m.deps.Pipeline.QRAvailable() {
			m.debug.lastErr = "识别引擎未就绪"
			return
		}
		res, err := m.deps.Pipeline.DecodeQRRegionWithPoints(img, x, y, w, h)
		if err != nil {
			m.debug.lastErr = err.Error()
			return
		}
		var lines []string
		lines = append(lines, fmt.Sprintf("区域(%d,%d,%d,%d) 识别数量: %d，耗时: %dms", x, y, w, h, len(res), time.Since(start).Milliseconds()))
		for i, r := range res {
			lines = append(lines, fmt.Sprintf("#%d 文本=%s 角点=%v", i+1, r.Text, r.Points))
		}
		m.debug.outputText = strings.Join(lines, "\n")

	case debugModeBarcode:
		if !m.deps.Pipeline.HasBarcode() {
			m.debug.lastErr = "条码引擎未初始化"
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
		m.debug.outputText = fmt.Sprintf("条码文本: %s（上传后缀结果: %s_B）\n耗时: %dms",
			text, text, time.Since(start).Milliseconds())
	}
}
