package uiapp

import (
	"strings"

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
	Required    bool
}

// settingPathOptions configures a read-only path display + picker button row.
type settingPathOptions struct {
	ButtonText  string
	EmptyText   string
	Disabled    bool
	AllowClear  bool
	OnPick      func()
	OnClear     func()
	ClearButton string
}

// settingSection renders a titled group header followed by a bordered card
// container whose rows are automatically separated by 1px hairline dividers.
func settingSection(title, description string, rows ...func()) {
	settingSectionWithExtra(title, description, nil, rows...)
}

// settingSectionWithExtra renders a titled group header with an optional
// right-aligned action area (extra), followed by a bordered card container
// whose rows are automatically separated by 1px hairline dividers.
func settingSectionWithExtra(title, description string, extra func(), rows ...func()) {
	theme := ui.PageTheme()
	rim := theme.Foreground
	rim.Alpha *= 0.12

	ui.Column().FillWidth().Gap(settingHeaderGap).Children(func() {
		if title != "" || description != "" || extra != nil {
			ui.Row().FillWidth().Items(ui.Center).Gap(12).PadX(2).Children(func() {
				ui.Column().Grow(1).Basis(0).Gap(2).Children(func() {
					if title != "" {
						ui.Text(title).FontSize(settingSectionTitleSz).Weight(gfx.WeightSemibold)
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
		ui.Row().FillWidth().Items(ui.Center).Gap(3).Children(func() {
			ui.Text(meta.Title).FontSize(settingTitleFontSize).Weight(gfx.WeightSemibold)
			if meta.Required {
				ui.Text("*").FontSize(settingTitleFontSize).Color(ui.PageTheme().Danger).Bold()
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
		ui.Wrap(display).
			FontSize(settingDescFontSize + 1).
			Muted().
			MaxWidth(480).
			TextEnd()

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

// settingSwitchRow renders a right-aligned Viva Switch with an accessible label.
func settingSwitchRow(meta settingRowMeta, value *bool) bool {
	changed := false
	settingRow(meta, func() {
		if ui.Switch(value, "").Label(meta.Title).Changed() {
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
