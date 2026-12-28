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

// scrollingMenu keeps only the visible slice in the hit registry.
type scrollingMenu struct {
	menu
	point       *gfx.Point
	first, rows int
}

func (m *scrollingMenu) reveal(i int) {
	m.first = max(0, min(len(m.menu)-m.rows, max(i-m.rows+1, min(m.first, i))))
}
func (m *scrollingMenu) Navigate(current host.CommandID, dir int) host.CommandID {
	if m.rows <= 0 || m.rows >= len(m.menu) {
		return 0
	}
	i := -1
	if dir < 0 {
		i = 0
	}
	for j, item := range m.menu {
		if item.Command == current {
			i = j
			break
		}
	}
	for range m.menu {
		i = (i + dir + len(m.menu)) % len(m.menu)
		if !m.menu[i].Disabled {
			m.reveal(i)
			return m.menu[i].Command
		}
	}
	return 0
}
func (m *scrollingMenu) DrawOverlay(f *host.Frame, anchor gfx.Rect) gfx.Rect {
	rows := min(len(m.menu), int((f.Bounds.Bottom-f.Bounds.Top-2*f.Px(4)-2*f.Px(5))/max(1, f.Px(32))))
	if rows < 1 {
		return gfx.Rect{}
	}
	if rows != m.rows {
		m.rows = rows
		m.first = 0
		if cmd := m.InitialCommand(); cmd != 0 {
			for i, item := range m.menu {
				if item.Command == cmd {
					m.reveal(i)
					break
				}
			}
		}
	}
	if m.point != nil {
		p := *m.point
		anchor = rect(p.X, p.Y, p.X, p.Y)
	}
	b := m.menu[m.first:m.first+rows].draw(f, anchor, m.point != nil)
	if rows < len(m.menu) && b.Right-b.Left >= f.Px(8) {
		h := int64(b.Bottom - b.Top - 2*f.Px(5))
		length := min(h, max(int64(f.Px(9)), h*int64(rows)/int64(len(m.menu))))
		y := b.Top + f.Px(5) + int32((h-length)*int64(m.first)/int64(len(m.menu)-rows))
		f.Fill(rect(b.Right-f.Px(5), y, b.Right-f.Px(2), y+int32(length)), f.Theme.BorderStrong)
	}
	return b
}

func openMenu(w *host.Window, anchor host.WidgetID, items []MenuItem, point *gfx.Point) bool {
	if len(items) == 0 {
		return false
	}
	seen := make(map[host.CommandID]struct{}, len(items))
	for _, item := range items {
		if _, duplicate := seen[item.Command]; duplicate || item.Command == 0 {
			return false
		}
		seen[item.Command] = struct{}{}
	}
	snapshot := menu(slices.Clone(items))
	return w.OpenOverlay(anchor, &scrollingMenu{menu: snapshot, point: point})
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
