package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// Drawer is a top-layer client sheet. Draw it last in View.Draw and give
// underlying TextFieldIn calls an empty viewport while Open is true.
type Drawer struct {
	Open   bool
	Title  string
	Width  int32
	scroll ScrollView
	// ContentHeight is optional logical height for the scrolling body.
	ContentHeight int32
}

func (d *Drawer) ScrollCommand(id host.WidgetID) host.CommandID {
	return host.CommandID(host.HashID(id, 7001))
}

func (d *Drawer) Wheel(pt gfx.Point, delta int) bool {
	return d != nil && d.scroll.Wheel(pt, delta, 0)
}

func (d *Drawer) Drag(y int32, start bool) bool {
	return d != nil && d.scroll.Drag(y, start)
}

// HandleKey closes the top-layer drawer on Escape. Call it from KeyView.
func (d *Drawer) HandleKey(ev host.KeyEvent) bool {
	if d == nil || !d.Open || ev.Key != 27 {
		return false
	}
	d.Open = false
	return true
}

func (d *Drawer) panelRect(f *host.Frame, bounds gfx.Rect) gfx.Rect {
	if d == nil || f == nil {
		return gfx.Rect{}
	}
	w := d.Width
	if w <= 0 {
		w = 420
	}
	pw := min(f.Px(w), max(0, bounds.Right-bounds.Left-f.Px(48)))
	if pw <= 0 {
		pw = bounds.Right - bounds.Left
	}
	return rect(bounds.Right-pw, bounds.Top, bounds.Right, bounds.Bottom)
}

// Draw paints the dimming backdrop, intercepting hit and a right-side solid
// panel with title bar, close button and a built-in scrolling body. body gets
// translated content coordinates and the actual viewport for TextFieldIn.
func (d *Drawer) Draw(f *host.Frame, id host.WidgetID, closeCmd host.CommandID, bounds gfx.Rect, body func(f *host.Frame, content, viewport gfx.Rect)) {
	if d == nil || !d.Open || f == nil || bounds.Right <= bounds.Left || bounds.Bottom <= bounds.Top {
		return
	}
	c, px := f.Theme, f.Px
	panel := d.panelRect(f, bounds)
	mask := c.Text
	if c.IsDark() {
		mask = c.WorkspaceSurface
	}
	f.FillAlpha(bounds, mask, 96)
	if closeCmd != 0 {
		f.Hit(host.HashID(id, 1001), closeCmd, bounds)
	}
	blockCmd := host.CommandID(host.HashID(id, 1002))
	if blockCmd == 0 {
		blockCmd = 1
	}
	f.Hit(host.HashID(id, 1002), blockCmd, panel)
	f.Fill(panel, c.CardSurface)
	f.Fill(rect(panel.Left, panel.Top, panel.Left+1, panel.Bottom), c.Border)
	headerH := px(46)
	f.Text(rect(panel.Left+px(16), panel.Top+px(11), panel.Right-px(46), panel.Top+px(35)),
		gfx.FontBodyBold, c.Text, d.Title, gfx.AlignLeft)
	if closeCmd != 0 {
		Button(f, host.HashID(id, 1003), closeCmd,
			rect(panel.Right-px(40), panel.Top+px(8), panel.Right-px(8), panel.Top+px(38)), "×", 0)
	}
	f.Fill(rect(panel.Left, panel.Top+headerH-1, panel.Right, panel.Top+headerH), c.Border)
	area := rect(panel.Left+px(16), panel.Top+headerH+px(8), panel.Right-px(16), panel.Bottom-px(12))
	if area.Right <= area.Left || area.Bottom <= area.Top {
		return
	}
	contentH := area.Bottom - area.Top
	if d.ContentHeight > 0 {
		contentH = max(contentH, px(d.ContentHeight))
	}
	d.scroll.Draw(f, host.HashID(id, 1004), d.ScrollCommand(id), area, contentH, func(content, viewport gfx.Rect) {
		if body != nil {
			body(f, content, viewport)
		}
	})
}
