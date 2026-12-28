package widget

import (
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// Feedback belongs to one view. Call Tooltip for annotated controls, then
// Draw once at the end of each frame. No timer or goroutine is held here.
type Feedback struct {
	candidate, hover host.WidgetID
	anchor           gfx.Rect
	tip, message     string
	danger           bool
	ready, until     time.Time
}

// Tooltip registers the current hover. The last matching rectangle wins.
func (b *Feedback) Tooltip(f *host.Frame, id host.WidgetID, r gfx.Rect, text string) {
	p := f.Pointer
	if f.Inside && p.X >= r.Left && p.X < r.Right && p.Y >= r.Top && p.Y < r.Bottom {
		b.candidate, b.anchor, b.tip = id, r, text
	}
}

// Toast replaces the current message. An empty message dismisses it.
func (b *Feedback) Toast(w *host.Window, text string, danger bool) {
	b.message, b.danger, b.until = text, danger, time.Now().Add(2500*time.Millisecond)
	w.Invalidate()
}

func (b *Feedback) Draw(f *host.Frame) {
	b.drawAt(f, time.Now())
}

func (b *Feedback) drawAt(f *host.Frame, now time.Time) {
	id := b.candidate
	b.candidate = 0
	if !f.CanNotify() {
		b.hover = 0
		return
	}
	if b.message != "" && now.Before(b.until) {
		b.hover = 0
		f.Notice(paintToast(f, b.message, b.danger))
		f.WakeAt(b.until)
		return
	}
	b.message = ""
	if b.hover != id {
		b.hover, b.ready = id, now.Add(500*time.Millisecond)
	}
	if id == 0 {
		b.tip = ""
		return
	}
	if now.Before(b.ready) {
		f.WakeAt(b.ready)
		return
	}
	f.Notice(paintTooltip(f, b.anchor, b.tip))
}
