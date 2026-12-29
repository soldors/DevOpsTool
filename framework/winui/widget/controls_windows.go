// Package widget provides immediate-mode controls for host frames. Persistent
// state belongs to the caller. Buttons and tabs only emit typed commands.
package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

func rect(l, t, r, b int32) gfx.Rect     { return gfx.Rect{Left: l, Top: t, Right: r, Bottom: b} }
func inset(b gfx.Rect, n int32) gfx.Rect { return rect(b.Left+n, b.Top+n, b.Right-n, b.Bottom-n) }

func rounded(f *host.Frame, r gfx.Rect, radius int32, c gfx.Color) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	radius = min(radius, (r.Right-r.Left)/2, (r.Bottom-r.Top)/2)
	if radius <= 0 {
		f.Fill(r, c)
		return
	}
	l, t, x, y := r.Left+radius, r.Top+radius, r.Right-radius, r.Bottom-radius
	for _, p := range [...]gfx.Point{{X: l, Y: t}, {X: x, Y: t}, {X: l, Y: y}, {X: x, Y: y}} {
		f.Raster.Circle(f.DC, p, radius, c, 0)
	}
	f.Fill(rect(r.Left, t, r.Right, y), c)
	f.Fill(rect(l, r.Top, x, r.Bottom), c)
}

// Panel paints a rounded surface with a single physical pixel outline.
// Radius is in physical pixels, just like the rectangle.
func Panel(f *host.Frame, r gfx.Rect, radius int32, edge, fill gfx.Color) {
	rounded(f, r, radius, edge)
	rounded(f, inset(r, 1), radius-1, fill)
}

type Style uint8

const (
	Selected Style = 1 << iota
	Primary
	Disabled
	Dropdown
)

// Button registers a focusable command unless Disabled is set.
func Button(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, label string, style Style) host.State {
	var s host.State
	c := f.Theme
	fill, border, ink := c.CardSurface, c.Border, c.Text
	role := gfx.FontBody
	if style&Disabled != 0 {
		fill, border, ink = c.Bar, c.SoftBorder, c.DisabledText
	} else {
		s = f.Hit(id, cmd, r)
		if style&Primary != 0 {
			fill, ink, role = c.Primary, c.PrimaryText, gfx.FontBodyBold
			if s.Hovered || s.Focused {
				fill = c.AccentHover
			}
			if s.Pressed {
				fill = c.AccentPressed
			}
			border = fill
		} else {
			if style&Selected != 0 {
				fill, border, ink = c.AccentSoft, c.CardHoverBorder, c.AccentText
			}
			if s.Hovered || s.Focused {
				fill, border, ink = c.AccentSoft, c.Accent, c.AccentText
			}
			if s.Pressed {
				fill = c.Pressed
			}
		}
	}
	Panel(f, r, f.Px(7), border, fill)
	if style&Dropdown != 0 && r.Right-r.Left >= f.Px(32) {
		x, y := r.Right-f.Px(15), (r.Top+r.Bottom)/2
		d := f.Px(7)
		f.Raster.Glyph(f.DC, rect(x-d, y-d, x+d, y+d), gfx.GlyphChevronDown, ink)
		r.Left += f.Px(4)
		r.Right -= f.Px(20)
	}
	f.Text(r, role, ink, label, gfx.AlignCenter)
	return s
}

type Tab struct {
	Command host.CommandID
	Label   string
}

// Tabs uses each command as a stable local key within group.
func Tabs(f *host.Frame, group host.WidgetID, r gfx.Rect, tabs []Tab, active host.CommandID) {
	n := int32(len(tabs))
	if n == 0 || r.Right <= r.Left {
		return
	}
	gap := min(f.Px(6), (r.Right-r.Left)/n)
	width := r.Right - r.Left + gap
	for i, tab := range tabs {
		x := int32(i)
		box := rect(r.Left+width*x/n, r.Top, r.Left+width*(x+1)/n-gap, r.Bottom)
		var style Style
		if tab.Command == active {
			style = Selected
		}
		Button(f, host.HashID(group, uint64(tab.Command)), tab.Command, box, tab.Label, style)
	}
}

// TextField paints a shell and mounts an IME-aware native edit.
// Keep the edit pointer and ID stable across frames.
func TextField(f *host.Frame, id host.WidgetID, e *host.Edit, r gfx.Rect) (host.State, error) {
	return textField(f, id, e, r, r)
}

func textField(f *host.Frame, id host.WidgetID, e *host.Edit, r, viewport gfx.Rect) (host.State, error) {
	c, px := f.Theme, f.Px
	box := inset(r, px(7))
	if e == nil || !e.Multiline {
		_, line := f.Fonts.Font(gfx.FontBody).MeasureText(f.DC, "输入")
		top := (r.Top + r.Bottom - line) / 2
		box = rect(r.Left+px(10), top, r.Right-px(10), top+line)
	}
	clip := intersectField(inset(r, 1), viewport)
	s, err := f.Edit(id, e, box, clip)
	edge := c.Border
	if s.Focused {
		edge = c.Accent
	}
	if err != nil {
		edge = c.Danger
	}
	Panel(f, intersectField(r, viewport), px(7), edge, c.Search)
	return s, err
}
