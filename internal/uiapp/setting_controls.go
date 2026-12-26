package uiapp

import (
	"strings"
	"time"

	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/style"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/inputnumber"
)

// Unified design tokens for Micros Scan settings views.
// Keep these values aligned with docs/ui-style-guide.md.
const (
	settingSectionGap     float32 = 20
	settingHeaderGap      float32 = 8
	settingRowPadX        float32 = 20
	settingRowPadY        float32 = 14
	settingRowGap         float32 = 24
	settingTitleFontSize  float32 = 14
	settingDescFontSize   float32 = 12
	settingSectionTitleSz float32 = 15

	settingNumberWidth float32 = 160
	settingTextWidth   float32 = 260
	settingSelectWidth float32 = 220
)

// settingRowMeta describes the left-side copy of a single setting row.
type settingRowMeta struct {
	Title       string
	Description string
	Tooltip     string
	Required    bool
}

// settingHelpIcon is a circled question-mark vector glyph (24x24 Lucide style)
// used for hover-only setting descriptions.
var settingHelpIcon = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		// Outer circle (cx=12, cy=12, r=10, k=0.5523)
		gfx.MoveTo(22, 12),
		gfx.CubicTo(22, 17.523, 17.523, 22, 12, 22),
		gfx.CubicTo(6.477, 22, 2, 17.523, 2, 12),
		gfx.CubicTo(2, 6.477, 6.477, 2, 12, 2),
		gfx.CubicTo(17.523, 2, 22, 6.477, 22, 12),
		gfx.ClosePath(),
		// Question mark curve and stem
		gfx.MoveTo(9.2, 9.0),
		gfx.CubicTo(9.2, 7.5, 10.4, 6.8, 12.0, 6.8),
		gfx.CubicTo(13.6, 6.8, 14.8, 7.8, 14.8, 9.3),
		gfx.CubicTo(14.8, 11.1, 12.0, 11.5, 12.0, 13.2),
		// Question mark dot
		gfx.MoveTo(12.0, 17.0),
		gfx.LineTo(12.01, 17.0),
	},
}

// settingChevronDownIcon is a 24x24 downward chevron glyph for collapsible headers.
var settingChevronDownIcon = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(6, 9),
		gfx.LineTo(12, 15),
		gfx.LineTo(18, 9),
	},
}

// settingChevronUpIcon is a 24x24 upward chevron glyph for expanded headers.
var settingChevronUpIcon = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(18, 15),
		gfx.LineTo(12, 9),
		gfx.LineTo(6, 15),
	},
}

// settingCopyIcon is a 24x24 copy vector glyph (24x24 Lucide style).
var settingCopyIcon = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(10, 8),
		gfx.LineTo(20, 8),
		gfx.QuadTo(22, 8, 22, 10),
		gfx.LineTo(22, 20),
		gfx.QuadTo(22, 22, 20, 22),
		gfx.LineTo(10, 22),
		gfx.QuadTo(8, 22, 8, 20),
		gfx.LineTo(8, 10),
		gfx.QuadTo(8, 8, 10, 8),
		gfx.ClosePath(),
		gfx.MoveTo(4, 16),
		gfx.QuadTo(2, 16, 2, 14),
		gfx.LineTo(2, 4),
		gfx.QuadTo(2, 2, 4, 2),
		gfx.LineTo(14, 2),
		gfx.QuadTo(16, 2, 16, 4),
	},
}

// settingPathOptions configures a read-only path display + picker button row.
type settingPathOptions struct {
	ButtonText     string
	HitLabel       string
	EmptyText      string
	Disabled       bool
	AllowClear     bool
	AllowCopy      bool
	HighlightEmpty bool
	UseTintButton  bool
	OnPick         func()
	OnClear        func()
	OnCopy         func(path string)
	ClearButton    string
}

type statusPillKind uint8

const (
	pillSuccess statusPillKind = iota
	pillWarning
	pillDanger
	pillInfo
	pillMuted
)

func isDarkTheme(theme gfx.Theme) bool {
	return theme.Background.Red < 0.5
}

func softButtonColors(theme gfx.Theme, hovered, pressed bool) (bg, fg gfx.Color) {
	if isDarkTheme(theme) {
		bg = gfx.RGB(39, 39, 44)
		if pressed {
			bg = gfx.RGB(60, 60, 68)
		} else if hovered {
			bg = gfx.RGB(50, 50, 56)
		}
		return bg, theme.Foreground
	}
	bg = gfx.RGB(237, 237, 240)
	if pressed {
		bg = gfx.RGB(217, 217, 223)
	} else if hovered {
		bg = gfx.RGB(226, 226, 231)
	}
	return bg, theme.SecondaryForeground
}

func tintButtonColors(theme gfx.Theme, hovered, pressed bool) (bg, fg gfx.Color) {
	if isDarkTheme(theme) {
		bg = gfx.RGBA(56, 189, 248, 0.16)
		if pressed {
			bg = gfx.RGBA(56, 189, 248, 0.28)
		} else if hovered {
			bg = gfx.RGBA(56, 189, 248, 0.24)
		}
		return bg, gfx.RGB(96, 165, 250)
	}
	bg = gfx.RGB(232, 241, 255)
	if pressed {
		bg = gfx.RGB(204, 224, 255)
	} else if hovered {
		bg = gfx.RGB(218, 233, 255)
	}
	return bg, gfx.RGB(0, 102, 204)
}

func statusPillPalette(theme gfx.Theme, kind statusPillKind) (bg, fg gfx.Color, icon *gfx.Icon) {
	dark := isDarkTheme(theme)
	switch kind {
	case pillSuccess:
		if dark {
			return gfx.RGBA(34, 197, 94, 0.16), gfx.RGB(74, 222, 128), &iconCheckCircle
		}
		return gfx.RGB(232, 248, 238), gfx.RGB(21, 128, 61), &iconCheckCircle
	case pillWarning:
		if dark {
			return gfx.RGBA(245, 158, 11, 0.16), gfx.RGB(251, 191, 36), &iconAlertTriangle
		}
		return gfx.RGB(254, 243, 199), gfx.RGB(180, 83, 9), &iconAlertTriangle
	case pillDanger:
		if dark {
			return gfx.RGBA(248, 113, 113, 0.16), gfx.RGB(248, 113, 113), &iconXCircle
		}
		return gfx.RGB(254, 226, 226), gfx.RGB(220, 38, 38), &iconXCircle
	case pillInfo:
		if dark {
			return gfx.RGBA(56, 189, 248, 0.16), gfx.RGB(56, 189, 248), &iconInfoCircle
		}
		return gfx.RGB(224, 242, 254), gfx.RGB(3, 105, 161), &iconInfoCircle
	default:
		return theme.Muted, theme.MutedForeground, nil
	}
}

func statusPill(kind statusPillKind, label string) {
	theme := *ui.PageTheme()
	bg, fg, icon := statusPillPalette(theme, kind)
	ui.Row().
		PadX(8).
		PadY(3).
		Radius(gfx.RadiusFull).
		Background(bg).
		Items(ui.Center).
		Gap(4).
		Shrink(0).
		Children(func() {
			if icon != nil {
				ui.Icon(*icon).Size(12, 12).Color(fg).Shrink(0)
			}
			ui.Text(label).FontSize(theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Color(fg)
		})
}

func engineTypePill(engine string) {
	theme := *ui.PageTheme()
	var (
		bg, fg gfx.Color
		icon   gfx.Icon
		label  string
	)
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "qrcode", "wechatqrcode", "qr":
		bg, fg, _ = statusPillPalette(theme, pillInfo)
		icon = iconQRCode
		label = "二维码"
	case "barcode", "zxing":
		bg = theme.Secondary
		fg = theme.Foreground
		icon = iconBarcode
		label = "一维码"
	default:
		return
	}
	ui.Row().
		PadX(7).
		PadY(3).
		Radius(gfx.RadiusFull).
		Background(bg).
		Items(ui.Center).
		Gap(4).
		Shrink(0).
		Children(func() {
			ui.Icon(icon).Size(12, 12).Color(fg).Shrink(0)
			ui.Text(label).FontSize(theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Color(fg)
		})
}

func softButton(label, hitLabel string, disabled bool) bool {
	return softIconButton(label, hitLabel, gfx.Icon{}, disabled)
}

func softIconButton(label, hitLabel string, icon gfx.Icon, disabled bool) bool {
	theme := *ui.PageTheme()
	if hitLabel == "" {
		hitLabel = label
	}
	bg, fg := softButtonColors(theme, false, false)
	hoverBg, _ := softButtonColors(theme, true, false)
	pressBg, _ := softButtonColors(theme, true, true)
	btn := ui.ButtonBase(hitLabel).
		Height(30).
		PadX(11).
		Radius(theme.Metrics.RadiusControl).
		Background(bg).
		Items(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Disabled(disabled).
		Hover(ui.Look{}.Background(hoverBg)).
		Pressed(ui.Look{}.Background(pressBg)).
		Focus(ui.Look{}.Ring(3, theme.Ring))
	if disabled {
		fg.Alpha *= 0.48
	}
	return btn.Children(func() {
		ui.Row().Items(ui.Center).Gap(5).Children(func() {
			if len(icon.Commands) > 0 {
				ui.Icon(icon).Size(13, 13).Color(fg).Shrink(0)
			}
			ui.Text(label).FontSize(settingDescFontSize).Weight(gfx.WeightMedium).Color(fg)
		})
	}).Clicked()
}

func tintButton(label string, disabled bool) bool {
	theme := *ui.PageTheme()
	bg, fg := tintButtonColors(theme, false, false)
	hoverBg, _ := tintButtonColors(theme, true, false)
	pressBg, _ := tintButtonColors(theme, true, true)
	btn := ui.ButtonBase(label).
		Height(30).
		PadX(11).
		Radius(theme.Metrics.RadiusControl).
		Background(bg).
		Items(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Disabled(disabled).
		Hover(ui.Look{}.Background(hoverBg)).
		Pressed(ui.Look{}.Background(pressBg)).
		Focus(ui.Look{}.Ring(3, theme.Ring))
	if disabled {
		fg.Alpha *= 0.48
	}
	return btn.Children(func() {
		ui.Text(label).FontSize(settingDescFontSize).Weight(gfx.WeightMedium).Color(fg)
	}).Clicked()
}

func textTintButton(label string, disabled bool) bool {
	theme := *ui.PageTheme()
	_, fg := tintButtonColors(theme, false, false)
	if disabled {
		fg.Alpha *= 0.48
	}
	return ui.ButtonBase(label).
		Height(30).
		PadX(6).
		Radius(theme.Metrics.RadiusControl).
		Items(ui.Center).
		Justify(ui.Center).
		Shrink(0).
		Disabled(disabled).
		Hover(ui.Look{}.Opacity(0.75)).
		Pressed(ui.Look{}.Opacity(0.55)).
		Focus(ui.Look{}.Ring(3, theme.Ring)).
		Children(func() {
			ui.Text(label).FontSize(settingDescFontSize).Weight(gfx.WeightMedium).Color(fg)
		}).Clicked()
}

func searchTextField(value *string, hitLabel, placeholder string) bool {
	theme := *ui.PageTheme()
	rim := theme.Foreground
	rim.Alpha *= 0.09
	bg := theme.CardElevated
	if isDarkTheme(theme) {
		bg = gfx.RGB(34, 34, 38)
	} else {
		bg = gfx.RGB(239, 239, 242)
	}
	changed := false
	ui.Row().
		Grow(1).
		Basis(0).
		MinWidth(180).
		Height(36).
		PadLeft(11).
		PadRight(6).
		Radius(10).
		Background(bg).
		Border(1, rim).
		Items(ui.Center).
		Gap(6).
		Children(func() {
			ui.Icon(iconSearch).Size(15, 15).Color(theme.MutedForeground).Shrink(0)
			if ui.TextField(value, hitLabel, placeholder).Grow(1).Changed() {
				changed = true
			}
			if strings.TrimSpace(*value) != "" {
				if ui.Button("清除").Ghost().Small().Clicked() {
					*value = ""
					changed = true
				}
			}
		})
	return changed
}

func smoothReveal(header ui.Box, open bool, body func()) {
	target := float32(0)
	if open {
		target = 1
	}
	progress := base.Canvas().Animate(header.N().ID, 0, target, gfx.Motion{
		Duration: 200 * time.Millisecond,
		Easing:   gfx.EaseInOut,
	})
	if (open || progress > 0.01) && body != nil {
		ui.Column().FillWidth().Reveal(progress).Children(body)
	}
}

func detailCodeBox(sel *ui.TextSelectionState, content string, isErr bool, copyBtnLabel, copyHitLabel string, onCopy func()) {
	theme := *ui.PageTheme()
	rim := theme.Foreground
	rim.Alpha *= 0.09
	bg := gfx.RGB(246, 247, 249)
	fg := theme.Foreground
	if isDarkTheme(theme) {
		bg = gfx.RGB(18, 18, 21)
	}
	if isErr {
		fg = theme.Danger
	}
	ui.Column().FillWidth().Gap(8).Items(ui.Start).Children(func() {
		ui.Column().
			FillWidth().
			PadX(14).
			PadY(10).
			Radius(10).
			Background(bg).
			Border(1, rim).
			Children(func() {
				ui.TextSelectionArea(sel).FillWidth().Children(func() {
					ui.Wrap(content).FontSize(settingDescFontSize).Color(fg)
				})
			})
		if copyBtnLabel != "" && onCopy != nil {
			if softIconButton(copyBtnLabel, copyHitLabel, settingCopyIcon, false) {
				onCopy()
			}
		}
	})
}

// settingSection renders a titled group header followed by a bordered card
// container whose rows are automatically separated by 1px hairline dividers.
func settingSection(title, description string, rows ...func()) {
	settingSectionFull(title, "", "", description, nil, rows...)
}

// settingSectionWithTooltip renders a titled group header with a hover-only '?'
// help icon beside the title. When tooltipLabel is empty, title+"说明" is used.
func settingSectionWithTooltip(title, tooltipLabel, titleTooltip, description string, rows ...func()) {
	settingSectionFull(title, tooltipLabel, titleTooltip, description, nil, rows...)
}

// settingSectionWithExtra renders a titled group header with an optional
// right-aligned action area (extra), followed by a bordered card container
// whose rows are automatically separated by 1px hairline dividers.
func settingSectionWithExtra(title, description string, extra func(), rows ...func()) {
	settingSectionFull(title, "", "", description, extra, rows...)
}

func settingSectionFull(title, titleTooltipLabel, titleTooltip, description string, extra func(), rows ...func()) {
	theme := ui.PageTheme()
	rim := theme.Foreground
	rim.Alpha *= 0.12

	ui.Column().FillWidth().Gap(settingHeaderGap).Children(func() {
		if title != "" || description != "" || extra != nil {
			ui.Row().FillWidth().Items(ui.Center).Gap(12).PadX(2).Children(func() {
				ui.Column().Grow(1).Basis(0).Gap(2).Children(func() {
					if title != "" {
						ui.Row().Items(ui.Center).Gap(6).Children(func() {
							ui.Text(title).FontSize(settingSectionTitleSz).Weight(gfx.WeightSemibold)
							if titleTooltip != "" {
								hitLabel := strings.TrimSpace(titleTooltipLabel)
								if hitLabel == "" {
									hitLabel = title + "说明"
								}
								ui.Icon(settingHelpIcon).
									Size(15, 15).
									Muted().
									HitWith(ui.ID(), hitLabel, gfx.HitOptions{SkipFocus: true}).
									HitOutset(4, 4, 4, 4).
									Hover(ui.Look{}.Color(theme.Foreground)).
									Tooltip(titleTooltip).
									TooltipOn(ui.TooltipRight)
							}
						})
					}
					if description != "" {
						ui.Wrap(description).FontSize(settingDescFontSize).Muted()
					}
				})
				if extra != nil {
					ui.Row().Shrink(0).Items(ui.Center).Gap(8).Children(extra)
				}
			})
		}

		ui.Column().
			FillWidth().
			Background(theme.Card).
			Border(1, rim).
			Radius(theme.Metrics.RadiusSurface).
			Shadow(gfx.ShadowXS).
			Children(func() {
				rendered := 0
				for _, row := range rows {
					if row == nil {
						continue
					}
					if rendered > 0 {
						ui.Divider()
					}
					row()
					rendered++
				}
			})
	})
}

// settingCollapsibleSection renders a bordered card whose top header toggles
// expansion of the inner rows with a left-aligned chevron and smooth Reveal motion.
func settingCollapsibleSection(title, countLabel, summary string, open *bool, rows ...func()) {
	theme := ui.PageTheme()
	rim := theme.Foreground
	rim.Alpha *= 0.10

	ui.Column().
		FillWidth().
		Background(theme.Card).
		Border(1, rim).
		Radius(theme.Metrics.RadiusSurface).
		Shadow(gfx.ShadowXS).
		Children(func() {
			header := ui.DisclosureBase(open, title).
				FillWidth().
				PadX(settingRowPadX).
				PadY(settingRowPadY).
				Focus(ui.Look{}.Ring(3, theme.Ring)).
				Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
						chevron := iconChevronRight
						if *open {
							chevron = settingChevronDownIcon
						}
						ui.Icon(chevron).Size(15, 15).Muted().Shrink(0)
						ui.Column().Grow(1).Basis(0).Gap(2).Children(func() {
							ui.Row().Items(ui.Center).Gap(8).Children(func() {
								ui.Text(title).FontSize(settingTitleFontSize).Weight(gfx.WeightSemibold)
								if countLabel != "" {
									statusPill(pillMuted, countLabel)
								}
							})
							if summary != "" {
								ui.Wrap(summary).FontSize(settingDescFontSize).Muted()
							}
						})
					})
				})

			smoothReveal(header, *open, func() {
				for _, row := range rows {
					if row == nil {
						continue
					}
					ui.Divider()
					row()
				}
			})
		})
}

// settingRow renders the canonical horizontal setting row:
// left side holds title (+ optional required asterisk) and wrapped description;
// right side holds a vertically centered control region.
func settingRow(meta settingRowMeta, control func()) {
	ui.Row().
		FillWidth().
		PadX(settingRowPadX).
		PadY(settingRowPadY).
		Items(ui.Center).
		Gap(settingRowGap).
		Children(func() {
			renderSettingCopy(meta)
			ui.Row().Shrink(0).Items(ui.Center).Gap(10).Children(control)
		})
}

// settingBlockRow renders a vertical setting row for composite controls
// (such as multi-segment URL inputs) that need full row width beneath the copy.
func settingBlockRow(meta settingRowMeta, body func()) {
	ui.Column().
		FillWidth().
		PadX(settingRowPadX).
		PadY(settingRowPadY).
		Gap(10).
		Children(func() {
			renderSettingCopy(meta)
			if body != nil {
				body()
			}
		})
}

func renderSettingCopy(meta settingRowMeta) {
	ui.Column().Grow(1).Basis(0).Gap(3).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
			ui.Text(meta.Title).FontSize(settingTitleFontSize).Weight(gfx.WeightSemibold)
			if meta.Required {
				ui.Text("*").FontSize(settingTitleFontSize).Color(ui.PageTheme().Danger).Bold()
			}
			if meta.Tooltip != "" {
				ui.Icon(settingHelpIcon).
					Size(15, 15).
					Muted().
					HitWith(ui.ID(), meta.Title+"说明", gfx.HitOptions{SkipFocus: true}).
					HitOutset(4, 4, 4, 4).
					Hover(ui.Look{}.Color(ui.PageTheme().Foreground)).
					Tooltip(meta.Tooltip).
					TooltipOn(ui.TooltipRight)
			}
		})
		if meta.Description != "" {
			ui.Wrap(meta.Description).FontSize(settingDescFontSize).Muted()
		}
	})
}

// settingInfoRow renders a read-only value preview on the right without an action button.
func settingInfoRow(meta settingRowMeta, value, emptyText string) {
	display := strings.TrimSpace(value)
	if display == "" {
		display = emptyText
		if display == "" {
			display = "未设置"
		}
	}
	settingRow(meta, func() {
		ui.Wrap(display).
			FontSize(settingDescFontSize + 1).
			Muted().
			MaxWidth(480).
			TextEnd()
	})
}

// settingPathRow renders a read-only value preview with a right-aligned picker
// button (and an optional Clear button when AllowClear is true and value is non-empty).
func settingPathRow(meta settingRowMeta, value string, opts settingPathOptions) {
	btnText := strings.TrimSpace(opts.ButtonText)
	if btnText == "" {
		btnText = "选择"
	}
	clearText := strings.TrimSpace(opts.ClearButton)
	if clearText == "" {
		clearText = "清空"
	}
	display := strings.TrimSpace(value)
	isEmpty := display == ""
	if isEmpty {
		display = opts.EmptyText
		if display == "" {
			display = "未设置"
		}
	}

	btnHitLabel := strings.TrimSpace(opts.HitLabel)
	if btnHitLabel == "" {
		btnHitLabel = btnText
	}

	settingRow(meta, func() {
		theme := ui.PageTheme()
		if opts.HighlightEmpty && isEmpty {
			ui.Row().
				PadX(10).
				PadY(5).
				Border(1.5, theme.Danger).
				Radius(theme.Metrics.RadiusControl).
				Items(ui.Center).
				Children(func() {
					ui.Wrap(display).
						FontSize(settingDescFontSize + 1).
						Color(theme.Danger).
						MaxWidth(420).
						TextEnd()
				})
		} else if opts.AllowCopy && !isEmpty {
			copyLabel := "复制" + meta.Title
			ui.Wrap(display).
				FontSize(settingDescFontSize).
				Muted().
				MaxWidth(340).
				TextEnd()
			if softIconButton("复制", copyLabel, settingCopyIcon, opts.Disabled) {
				if opts.OnCopy != nil {
					opts.OnCopy(display)
				}
			}
		} else {
			ui.Wrap(display).
				FontSize(settingDescFontSize).
				Muted().
				MaxWidth(420).
				TextEnd()
		}

		if opts.AllowClear && !isEmpty {
			if textTintButton(clearText, opts.Disabled) {
				if opts.OnClear != nil {
					opts.OnClear()
				}
			}
		}

		if opts.UseTintButton && isEmpty {
			if tintButton(btnHitLabel, opts.Disabled) {
				if opts.OnPick != nil {
					opts.OnPick()
				}
			}
		} else if softButton(btnText, btnHitLabel, opts.Disabled) {
			if opts.OnPick != nil {
				opts.OnPick()
			}
		}
	})
}

// settingNumberRow renders a Viva inputnumber stepper ([-] [value] [+]) on the right.
func settingNumberRow(meta settingRowMeta, ctrl *inputnumber.InputNumber, value *float64) bool {
	changed := false
	settingRow(meta, func() {
		ctrl.View(meta.Title, value).Width(settingNumberWidth)
		if ctrl.Changed() {
			changed = true
		}
	})
	return changed
}

// settingChoiceRow renders a segmented control (ui.Choice) for 2-4 fixed options.
func settingChoiceRow[T comparable](meta settingRowMeta, value *T, options []T, label func(T) string) bool {
	changed := false
	settingRow(meta, func() {
		if ui.Choice(value, options, label).Changed() {
			changed = true
		}
	})
	return changed
}

// settingSelectRow renders a dropdown select (ui.Select) when a fixed option list
// has more than 4 choices or long option labels.
func settingSelectRow[T comparable](meta settingRowMeta, value *T, options []T, label func(T) string, width ...float32) bool {
	w := settingSelectWidth
	if len(width) > 0 && width[0] > 0 {
		w = width[0]
	}
	changed := false
	settingRow(meta, func() {
		if ui.Select(value, options, label).Width(w).Changed() {
			changed = true
		}
	})
	return changed
}

// microsButtonRecipe applies solid high-contrast danger fills, soft borderless secondary fills, and subtle shadows on primary/danger buttons.
func microsButtonRecipe(theme gfx.Theme, variant style.ButtonVariant, state gfx.State) style.ButtonLook {
	look := components.ButtonRecipe(theme, variant, state)
	look.Radius = theme.Metrics.RadiusControl
	switch variant {
	case style.VariantPrimary:
		look.Shadow = gfx.ShadowXS
	case style.VariantDanger:
		bg := gfx.RGB(220, 38, 38)
		fg := gfx.RGB(255, 255, 255)
		if !state.Disabled {
			if state.Pressed {
				bg = gfx.RGB(185, 28, 28)
			} else if state.Hovered {
				if isDarkTheme(theme) {
					bg = gfx.RGB(239, 68, 68)
				} else {
					bg = gfx.RGB(197, 29, 29)
				}
			}
		} else {
			bg.Alpha *= 0.50
			fg.Alpha *= 0.72
		}
		look.Background = bg
		look.Foreground = fg
		look.Filled = true
		look.Bordered = false
		look.Shadow = gfx.ShadowXS
	case style.VariantSecondary:
		bg, fg := softButtonColors(theme, !state.Disabled && state.Hovered, !state.Disabled && state.Pressed)
		if state.Disabled {
			bg.Alpha *= 0.5
			fg.Alpha *= 0.5
		}
		look.Background = bg
		look.Foreground = fg
		look.Filled = true
		look.Bordered = false
	}
	return look
}

// microsTextEntryRecipe gives text inputs a soft filled neutral surface that lifts to card white on focus.
func microsTextEntryRecipe(theme gfx.Theme, state gfx.State) style.TextEntryLook {
	look := components.TextEntryRecipe(theme, state)
	look.Radius = theme.Metrics.RadiusControl
	if state.Focused {
		look.Fill = theme.Card
		look.Border = theme.Ring
		look.BorderWidth = 1
		return look
	}
	if isDarkTheme(theme) {
		look.Fill = gfx.RGB(34, 34, 38)
	} else {
		look.Fill = gfx.RGB(239, 239, 242)
	}
	look.Border = gfx.RGBA(0, 0, 0, 0)
	look.BorderWidth = 0
	look.Shadow = gfx.ShadowNone
	return look
}

// microsSelectRecipe aligns select triggers with the soft filled input surface.
func microsSelectRecipe(theme gfx.Theme, state gfx.State, placeholder bool) (style.TextEntryLook, gfx.Color, gfx.Color) {
	baseLook := components.SelectRecipe(theme, state, placeholder)
	surface := microsTextEntryRecipe(theme, state)
	return surface, baseLook.Foreground, baseLook.Chevron
}

// microsSwitchRecipe adjusts Viva's default switch thumb color in dark mode
// so the thumb contrasts against the near-white DarkTheme.Primary track.
func microsSwitchRecipe(theme gfx.Theme, state gfx.State, progress float32) ui.SwitchLook {
	look := components.SwitchRecipe(theme, state, progress)
	if theme.Background.Red < 0.5 {
		thumbOff := theme.Foreground
		thumbOn := theme.PrimaryForeground
		if state.Disabled {
			thumbOff = theme.MutedForeground
			thumbOn = theme.Background
		}
		look.Thumb = thumbOff.Mix(thumbOn, progress)
	}
	return look
}

// settingSwitchRow renders a right-aligned Viva Switch with an accessible label.
func settingSwitchRow(meta settingRowMeta, value *bool) bool {
	changed := false
	settingRow(meta, func() {
		if ui.Switch(value, "").Label(meta.Title).SwitchRecipe(microsSwitchRecipe).Changed() {
			changed = true
		}
	})
	return changed
}

// settingTextRow renders a fixed-width single-line text field on the right.
func settingTextRow(meta settingRowMeta, value *string, placeholder string, width float32) bool {
	if width <= 0 {
		width = settingTextWidth
	}
	changed := false
	settingRow(meta, func() {
		if ui.TextField(value, meta.Title, placeholder).Width(width).Changed() {
			changed = true
		}
	})
	return changed
}
