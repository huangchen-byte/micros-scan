package uiapp

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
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
	EmptyText      string
	Disabled       bool
	AllowClear     bool
	AllowCopy      bool
	HighlightEmpty bool
	OnPick         func()
	OnClear        func()
	OnCopy         func(path string)
	ClearButton    string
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
			Radius(theme.Metrics.RadiusSurface + 2).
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
// expansion of the inner rows, displaying a compact summary when collapsed.
func settingCollapsibleSection(title, countLabel, summary string, open *bool, rows ...func()) {
	theme := ui.PageTheme()
	rim := theme.Foreground
	rim.Alpha *= 0.12
	hoverBg := theme.Foreground
	hoverBg.Alpha = 0.04
	pressedBg := theme.Foreground
	pressedBg.Alpha = 0.08

	ui.Column().
		FillWidth().
		Background(theme.Card).
		Border(1, rim).
		Radius(theme.Metrics.RadiusSurface + 2).
		Children(func() {
			ui.DisclosureBase(open, title).
				FillWidth().
				PadX(settingRowPadX).
				PadY(settingRowPadY).
				Hover(ui.Look{}.Background(hoverBg)).
				Pressed(ui.Look{}.Background(pressedBg)).
				Focus(ui.Look{}.Ring(3, theme.Ring)).
				Children(func() {
					ui.Row().FillWidth().Items(ui.Center).Gap(12).Children(func() {
						ui.Column().Grow(1).Basis(0).Gap(2).Children(func() {
							ui.Row().Items(ui.Center).Gap(8).Children(func() {
								ui.Text(title).FontSize(settingTitleFontSize).Weight(gfx.WeightSemibold)
								if countLabel != "" {
									ui.Badge(countLabel).Secondary()
								}
							})
							if summary != "" {
								ui.Wrap(summary).FontSize(settingDescFontSize).Muted()
							}
						})
						chevron := settingChevronDownIcon
						if *open {
							chevron = settingChevronUpIcon
						}
						ui.Icon(chevron).Size(16, 16).Muted().Shrink(0)
					})
				})

			if *open {
				for _, row := range rows {
					if row == nil {
						continue
					}
					ui.Divider()
					row()
				}
			}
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

	settingRow(meta, func() {
		theme := ui.PageTheme()
		if opts.HighlightEmpty && isEmpty {
			ui.Row().
				PadX(10).
				PadY(6).
				Border(1.5, theme.Danger).
				Radius(theme.Metrics.RadiusControl).
				Items(ui.Center).
				Children(func() {
					ui.Wrap(display).
						FontSize(settingDescFontSize + 1).
						Color(theme.Danger).
						MaxWidth(480).
						TextEnd()
				})
		} else if opts.AllowCopy && !isEmpty {
			hoverBg := theme.Foreground
			hoverBg.Alpha = 0.08
			pressedBg := theme.Foreground
			pressedBg.Alpha = 0.14
			copyLabel := "复制" + meta.Title
			ui.Row().Items(ui.Center).Gap(4).Children(func() {
				ui.Wrap(display).
					FontSize(settingDescFontSize + 1).
					Muted().
					MaxWidth(480).
					TextEnd()
				if ui.ButtonBase(copyLabel).
					Width(26).
					Height(26).
					Radius(theme.Metrics.RadiusControl).
					Items(ui.Center).
					Justify(ui.Center).
					Shrink(0).
					Hover(ui.Look{}.Background(hoverBg)).
					Pressed(ui.Look{}.Background(pressedBg)).
					Focus(ui.Look{}.Ring(3, theme.Ring)).
					Tooltip(copyLabel).
					TooltipOn(ui.TooltipBottom).
					Children(func() {
						ui.Icon(settingCopyIcon).Size(14, 14).Color(theme.MutedForeground)
					}).Clicked() {
					if opts.OnCopy != nil {
						opts.OnCopy(display)
					}
				}
			})
		} else {
			ui.Wrap(display).
				FontSize(settingDescFontSize + 1).
				Muted().
				MaxWidth(480).
				TextEnd()
		}

		if opts.AllowClear && !isEmpty {
			if ui.Button(clearText).Ghost().Small().Disabled(opts.Disabled).Clicked() {
				if opts.OnClear != nil {
					opts.OnClear()
				}
			}
		}

		if ui.Button(btnText).Outline().Disabled(opts.Disabled).Clicked() {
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
