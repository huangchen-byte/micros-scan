package uiapp

import (
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/base"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func windowControlsStyleFor(theme gfx.Theme) app.WindowControlsStyle {
	fg := theme.Foreground
	return app.WindowControlsStyle{
		Foreground: fg,
		Hover:      gfx.Color{Red: fg.Red, Green: fg.Green, Blue: fg.Blue, Alpha: 0.08},
		Pressed:    gfx.Color{Red: fg.Red, Green: fg.Green, Blue: fg.Blue, Alpha: 0.14},
		Minimize:   "最小化",
		Maximize:   "最大化",
		Restore:    "还原",
		CloseName:  "关闭",
	}
}

func renderToastsBelowTitlebar(t *ui.Toaster, topOffset float32) {
	base.CurrentPage().Toasts(t, func(t *ui.Toaster, scope gfx.Scope) {
		frame := base.CurrentFrame()
		canvas := frame.Surface
		t.SetActed(0)
		if canvas == nil || len(t.GetToasts()) == 0 {
			return
		}
		queue := t.QueuePtr()
		queue.Timeout, queue.Limit = t.Timeout, t.Limit
		now := ui.ClockEpoch.Add(canvas.Now())
		if id, ok := canvas.ClickTarget(); ok {
			if at, inside := id.In(scope); inside && at%3 != 0 {
				if at%3 == ui.ToastAction {
					t.SetActed(ui.ToastID(at / 3))
				}
				t.Close(ui.ToastID(at / 3))
			}
		}
		for {
			id, ok := queue.Expire(now)
			if !ok {
				break
			}
			at, _ := id.In(scope)
			t.Close(ui.ToastID(at / 3))
		}
		for i := 0; i < len(t.GetToasts()); i++ {
			item := &t.GetToasts()[i]
			if item.GetShown() {
				continue
			}
			evicted, ok := queue.AddFor(t.ID(item.GetN()), now, item.Kind == ui.ToastLoading, item.GetTimeout())
			item.SetShown(ok)
			if at, inside := evicted.In(scope); inside {
				t.Close(ui.ToastID(at / 3))
				i--
			}
		}
		held := false
		if at, ok := canvas.Hovered().In(scope); ok && at > 0 {
			held = true
		}
		if at, ok := canvas.Focused().In(scope); ok && at > 0 {
			held = true
		}
		t.SetStack(t.GetStack()[:0])
		for i := len(t.GetToasts()) - 1; i >= 0; i-- {
			item := &t.GetToasts()[i]
			if held {
				queue.Pause(t.ID(item.GetN()), now)
			} else {
				queue.Resume(t.ID(item.GetN()), now)
			}
			var dismiss gfx.ID
			if !item.GetHideClose() {
				dismiss = scope.At(int(item.GetN())*3 + ui.ToastClose)
			}
			toast := components.SonnerToast{
				Snapshot: components.ToastSnapshot{
					Title:       item.GetTitle(),
					Description: item.GetDescription(),
					Type:        toastKindComponent(item.Kind),
					SwipeX:      t.SwipeX(ui.ToastID(item.GetN())),
				},
				Scope:     t.ID(item.GetN()),
				DismissID: dismiss,
			}
			if item.GetAction() != "" {
				toast.ActionID, toast.ActionLabel = scope.At(int(item.GetN())*3+ui.ToastAction), item.GetAction()
			}
			t.SetStack(append(t.GetStack(), toast))
		}
		viewport := frame.GetBounds()
		if topOffset > 0 && viewport.Height > topOffset {
			viewport.Y += topOffset
			viewport.Height -= topOffset
		}
		components.PaintSonner(canvas, frame.Palette, viewport, t.GetStack(), components.SonnerOptions{
			Layer:    ui.ToastLayer,
			Expanded: held || t.Expanded,
			Position: components.ToastPosition(t.Position),
			Limit:    t.Limit,
		})
		if deadline, ok := queue.NextDeadline(); ok {
			canvas.RequestFrameIn(max(deadline.Sub(now), time.Millisecond))
		}
	})
}

func toastKindComponent(kind ui.ToastKind) components.ToastType {
	switch kind {
	case ui.ToastSuccess:
		return components.ToastSuccess
	case ui.ToastInfo:
		return components.ToastInfo
	case ui.ToastWarning:
		return components.ToastWarning
	case ui.ToastError:
		return components.ToastError
	case ui.ToastLoading:
		return components.ToastLoading
	default:
		return components.ToastDefault
	}
}

var themeSunIcon = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		// Center circle (cx=12, cy=12, r=4)
		gfx.MoveTo(16, 12),
		gfx.CubicTo(16, 14.209, 14.209, 16, 12, 16),
		gfx.CubicTo(9.791, 16, 8, 14.209, 8, 12),
		gfx.CubicTo(8, 9.791, 9.791, 8, 12, 8),
		gfx.CubicTo(14.209, 8, 16, 9.791, 16, 12),
		gfx.ClosePath(),
		// 8 rays
		gfx.MoveTo(12, 2), gfx.LineTo(12, 4),
		gfx.MoveTo(12, 20), gfx.LineTo(12, 22),
		gfx.MoveTo(2, 12), gfx.LineTo(4, 12),
		gfx.MoveTo(20, 12), gfx.LineTo(22, 12),
		gfx.MoveTo(4.93, 4.93), gfx.LineTo(6.34, 6.34),
		gfx.MoveTo(17.66, 17.66), gfx.LineTo(19.07, 19.07),
		gfx.MoveTo(19.07, 4.93), gfx.LineTo(17.66, 6.34),
		gfx.MoveTo(6.34, 17.66), gfx.LineTo(4.93, 19.07),
	},
}

var themeMoonIcon = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(20.5, 13.5),
		gfx.CubicTo(19.6, 17.8, 15.8, 21.0, 11.2, 21.0),
		gfx.CubicTo(6.1, 21.0, 2.0, 16.9, 2.0, 11.8),
		gfx.CubicTo(2.0, 7.2, 5.2, 3.4, 9.5, 2.5),
		gfx.CubicTo(8.3, 5.5, 8.9, 9.1, 11.4, 11.6),
		gfx.CubicTo(13.9, 14.1, 17.5, 14.7, 20.5, 13.5),
		gfx.ClosePath(),
	},
}

var iconChevronRight = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(9, 18),
		gfx.LineTo(15, 12),
		gfx.LineTo(9, 6),
	},
}

var iconSearch = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(19, 11),
		gfx.CubicTo(19, 15.418, 15.418, 19, 11, 19),
		gfx.CubicTo(6.582, 19, 3, 15.418, 3, 11),
		gfx.CubicTo(3, 6.582, 6.582, 3, 11, 3),
		gfx.CubicTo(15.418, 3, 19, 6.582, 19, 11),
		gfx.ClosePath(),
		gfx.MoveTo(21, 21),
		gfx.LineTo(16.65, 16.65),
	},
}

var iconExternalUpRight = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(7, 17),
		gfx.LineTo(17, 7),
		gfx.MoveTo(8, 7),
		gfx.LineTo(17, 7),
		gfx.LineTo(17, 16),
	},
}

var iconCheckCircle = gfx.Icon{
	ViewBox: 24,
	Stroke:  2.1,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(21.5, 12),
		gfx.CubicTo(21.5, 17.247, 17.247, 21.5, 12, 21.5),
		gfx.CubicTo(6.753, 21.5, 2.5, 17.247, 2.5, 12),
		gfx.CubicTo(2.5, 6.753, 6.753, 2.5, 12, 2.5),
		gfx.CubicTo(17.247, 2.5, 21.5, 6.753, 21.5, 12),
		gfx.ClosePath(),
		gfx.MoveTo(8.5, 12.2),
		gfx.LineTo(10.9, 14.6),
		gfx.LineTo(15.5, 9.8),
	},
}

var iconAlertTriangle = gfx.Icon{
	ViewBox: 24,
	Stroke:  2.1,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(10.29, 3.86),
		gfx.LineTo(1.82, 18),
		gfx.CubicTo(1.45, 18.63, 1.9, 19.5, 2.63, 19.5),
		gfx.LineTo(21.37, 19.5),
		gfx.CubicTo(22.1, 19.5, 22.55, 18.63, 22.18, 18),
		gfx.LineTo(13.71, 3.86),
		gfx.CubicTo(13.34, 3.24, 10.66, 3.24, 10.29, 3.86),
		gfx.ClosePath(),
		gfx.MoveTo(12, 9.5),
		gfx.LineTo(12, 13.0),
		gfx.MoveTo(12, 16.5),
		gfx.LineTo(12.01, 16.5),
	},
}

var iconXCircle = gfx.Icon{
	ViewBox: 24,
	Stroke:  2.1,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(21.5, 12),
		gfx.CubicTo(21.5, 17.247, 17.247, 21.5, 12, 21.5),
		gfx.CubicTo(6.753, 21.5, 2.5, 17.247, 2.5, 12),
		gfx.CubicTo(2.5, 6.753, 6.753, 2.5, 12, 2.5),
		gfx.CubicTo(17.247, 2.5, 21.5, 6.753, 21.5, 12),
		gfx.ClosePath(),
		gfx.MoveTo(14.8, 9.2),
		gfx.LineTo(9.2, 14.8),
		gfx.MoveTo(9.2, 9.2),
		gfx.LineTo(14.8, 14.8),
	},
}

var iconInfoCircle = gfx.Icon{
	ViewBox: 24,
	Stroke:  2.1,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(21.5, 12),
		gfx.CubicTo(21.5, 17.247, 17.247, 21.5, 12, 21.5),
		gfx.CubicTo(6.753, 21.5, 2.5, 17.247, 2.5, 12),
		gfx.CubicTo(2.5, 6.753, 6.753, 2.5, 12, 2.5),
		gfx.CubicTo(17.247, 2.5, 21.5, 6.753, 21.5, 12),
		gfx.ClosePath(),
		gfx.MoveTo(12, 16),
		gfx.LineTo(12, 12),
		gfx.MoveTo(12, 8),
		gfx.LineTo(12.01, 8),
	},
}

var iconQRCode = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		// Top-left finder
		gfx.MoveTo(3, 3), gfx.LineTo(10, 3), gfx.LineTo(10, 10), gfx.LineTo(3, 10), gfx.ClosePath(),
		// Top-right finder
		gfx.MoveTo(14, 3), gfx.LineTo(21, 3), gfx.LineTo(21, 10), gfx.LineTo(14, 10), gfx.ClosePath(),
		// Bottom-left finder
		gfx.MoveTo(3, 14), gfx.LineTo(10, 14), gfx.LineTo(10, 21), gfx.LineTo(3, 21), gfx.ClosePath(),
		// Bottom-right modules
		gfx.MoveTo(14, 14), gfx.LineTo(17, 14),
		gfx.MoveTo(21, 14), gfx.LineTo(21, 17),
		gfx.MoveTo(14, 18), gfx.LineTo(14, 21),
		gfx.MoveTo(18, 21), gfx.LineTo(21, 21),
	},
}

var iconBarcode = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(3, 5), gfx.LineTo(3, 19),
		gfx.MoveTo(7, 5), gfx.LineTo(7, 19),
		gfx.MoveTo(10, 5), gfx.LineTo(10, 19),
		gfx.MoveTo(14, 5), gfx.LineTo(14, 19),
		gfx.MoveTo(17, 5), gfx.LineTo(17, 19),
		gfx.MoveTo(21, 5), gfx.LineTo(21, 19),
	},
}
