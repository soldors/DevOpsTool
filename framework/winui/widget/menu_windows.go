package widget

import (
	"slices"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// MenuItem commands must be distinct and nonzero within a menu.
type MenuItem struct {
	Command           host.CommandID
	Label             string
	Checked, Disabled bool
}

type menu []MenuItem

func (items menu) InitialCommand() host.CommandID {
	for _, item := range items {
		if item.Checked && !item.Disabled {
			return item.Command
		}
	}
	return 0
}

// OpenMenu snapshots a compact command list. It is owned by w until an
// item is activated, the menu is dismissed or the anchor disappears.
func OpenMenu(w *host.Window, anchor host.WidgetID, items []MenuItem) bool {
	return openMenu(w, anchor, items, nil)
}

// OpenContextMenu keeps the triggering row as the focus anchor and positions
// the popup at the client point supplied to host.ContextView.
func OpenContextMenu(w *host.Window, anchor host.WidgetID, at gfx.Point, items []MenuItem) bool {
	return openMenu(w, anchor, items, &at)
}

type contextMenu struct {
	menu
	at gfx.Point
}

func (m contextMenu) DrawOverlay(f *host.Frame, _ gfx.Rect) gfx.Rect {
	return m.menu.draw(f, gfx.Rect{Left: m.at.X, Right: m.at.X, Top: m.at.Y, Bottom: m.at.Y}, true)
}

func openMenu(w *host.Window, anchor host.WidgetID, items []MenuItem, point *gfx.Point) bool {
	if len(items) == 0 {
		return false
	}
	for i, item := range items {
		if item.Command == 0 {
			return false
		}
		for _, prior := range items[:i] {
			if prior.Command == item.Command {
				return false
			}
		}
	}
	snapshot := menu(slices.Clone(items))
	if point != nil {
		return w.OpenOverlay(anchor, contextMenu{snapshot, *point})
	}
	return w.OpenOverlay(anchor, snapshot)
}

func menuRect(b, a gfx.Rect, width, height, gap int32) gfx.Rect {
	width = min(width, b.Right-b.Left)
	if width <= 0 || height <= 0 || height > b.Bottom-b.Top {
		return gfx.Rect{}
	}
	x := max(b.Left, min(a.Right-width, b.Right-width))
	y := a.Bottom + gap
	if y+height > b.Bottom && a.Top-b.Top > b.Bottom-a.Bottom {
		y = a.Top - gap - height
	}
	y = max(b.Top, min(y, b.Bottom-height))
	return rect(x, y, x+width, y+height)
}

func (items menu) DrawOverlay(f *host.Frame, anchor gfx.Rect) gfx.Rect {
	return items.draw(f, anchor, false)
}

func (items menu) draw(f *host.Frame, anchor gfx.Rect, context bool) gfx.Rect {
	c, px := f.Theme, f.Px
	pad, line := px(5), px(32)
	width := max(px(144), anchor.Right-anchor.Left)
	font := f.Fonts.Font(gfx.FontBody)
	for _, item := range items {
		n, _ := font.MeasureText(f.DC, item.Label)
		width = max(width, n+px(54))
	}
	if context && anchor.Left+width <= f.Bounds.Right-px(4) {
		anchor.Right += width
	}
	b := menuRect(inset(f.Bounds, px(4)), anchor, width, 2*pad+line*int32(len(items)), px(5))
	if b == (gfx.Rect{}) {
		return b
	}
	Panel(f, b, px(7), c.BorderStrong, c.Panel)
	for i, item := range items {
		y := b.Top + pad + int32(i)*line
		r := rect(b.Left+pad, y, b.Right-pad, y+line)
		ink := c.Text
		if item.Disabled {
			ink = c.DisabledText
		} else {
			state := f.Hit(f.ID(uint64(item.Command)), item.Command, r)
			if state.Focused {
				bg := c.AccentSoft
				if state.Pressed {
					bg = c.Pressed
				}
				rounded(f, r, px(5), bg)
				ink = c.AccentText
			}
		}
		if item.Checked {
			x, mid, d := r.Left+px(14), y+line/2, px(8)
			check := c.Accent
			if item.Disabled {
				check = c.DisabledText
			}
			f.Raster.Glyph(f.DC, rect(x-d, mid-d, x+d, mid+d), gfx.GlyphCheck, check)
		}
		r.Left += px(30)
		r.Right -= px(8)
		f.Text(r, gfx.FontBody, ink, item.Label, gfx.AlignLeft)
	}
	return b
}
