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
