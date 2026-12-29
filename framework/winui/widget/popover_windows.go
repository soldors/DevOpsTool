package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type Popover struct {
	Width, Height int32 // logical pixels; <=0 uses 260 x 180
	DrawContent   func(f *host.Frame, body gfx.Rect)
	Initial       host.CommandID
}

type popoverView struct {
	p Popover
}

func (v *popoverView) InitialCommand() host.CommandID { return v.p.Initial }

func (v *popoverView) DrawOverlay(f *host.Frame, anchor gfx.Rect) gfx.Rect {
	if f == nil || anchor.Right < anchor.Left {
		return gfx.Rect{}
	}
	p, px, c := v.p, f.Px, f.Theme
	w, h := p.Width, p.Height
	if w <= 0 {
		w = 260
	}
	if h <= 0 {
		h = 180
	}
	w, h = min(px(w), f.Bounds.Right-f.Bounds.Left-2*px(4)), min(px(h), f.Bounds.Bottom-f.Bounds.Top-2*px(4))
	if w <= 0 || h <= 0 {
		return gfx.Rect{}
	}
	gap := px(6)
	x, y := anchor.Left, anchor.Bottom+gap
	if y+h > f.Bounds.Bottom-px(4) {
		y = anchor.Top - gap - h
	}
	y = max(f.Bounds.Top+px(4), min(y, f.Bounds.Bottom-px(4)-h))
	x = max(f.Bounds.Left+px(4), min(x, f.Bounds.Right-px(4)-w))
	card := rect(x, y, x+w, y+h)
	Panel(f, card, px(8), c.BorderStrong, c.Panel)
	body := inset(card, px(12))
	if body.Right <= body.Left || body.Bottom <= body.Top || p.DrawContent == nil {
		return card
	}
	f.WithClip(card, func() { p.DrawContent(f, body) })
	return card
}

// OpenPopover opens a drawn content bubble anchored to a command that was
// visible in the last frame. Esc and clicks outside are dismissed by the
// host, which also restores focus to the anchor.
func OpenPopover(w *host.Window, anchor host.WidgetID, p Popover) bool {
	if w == nil || anchor == 0 || p.DrawContent == nil {
		return false
	}
	return w.OpenOverlay(anchor, &popoverView{p: p})
}
