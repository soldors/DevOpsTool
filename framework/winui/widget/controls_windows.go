// Package widget provides immediate-mode controls for host frames. Persistent
// state belongs to the caller. Buttons and tabs only emit typed commands.
package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// CommandID is narrower than WidgetID. Zero is reserved for passive controls.
func hashCommand(scope host.WidgetID, key uint64) host.CommandID {
	return max(1, host.CommandID(host.HashID(scope, key)))
}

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

// PanelAlpha paints the panel with one shared 8-bit opacity. Fully opaque
// panels use the ordinary Panel path. Translucent panels draw the inner fill
// with RoundedAlpha and an antialiased one-pixel ring whose mask excludes the
// inner shape, so no pixel receives both the edge and fill without overlap.
func PanelAlpha(f *host.Frame, r gfx.Rect, radius int32, edge, fill gfx.Color, alpha uint8) {
	if f == nil || f.Raster == nil || f.DC == 0 || alpha == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	if alpha == 255 {
		Panel(f, r, radius, edge, fill)
		return
	}
	radius = min(radius, (r.Right-r.Left)/2, (r.Bottom-r.Top)/2)
	inner := inset(r, 1)
	if inner.Right <= inner.Left || inner.Bottom <= inner.Top {
		f.Raster.RoundedAlpha(f.DC, r, radius, edge, alpha)
		return
	}
	f.Raster.RoundedAlpha(f.DC, inner, max(0, radius-1), fill, alpha)
	if radius <= 0 {
		f.Raster.FillAlpha(f.DC, rect(r.Left, r.Top, r.Right, r.Top+1), edge, alpha)
		f.Raster.FillAlpha(f.DC, rect(r.Left, r.Bottom-1, r.Right, r.Bottom), edge, alpha)
		f.Raster.FillAlpha(f.DC, rect(r.Left, r.Top+1, r.Left+1, r.Bottom-1), edge, alpha)
		f.Raster.FillAlpha(f.DC, rect(r.Right-1, r.Top+1, r.Right, r.Bottom-1), edge, alpha)
		return
	}
	alphaRing(f, r, inner, radius, max(0, radius-1), edge, alpha)
	l, t, x, y := r.Left+radius, r.Top+radius, r.Right-radius, r.Bottom-radius
	if x > l {
		f.Raster.FillAlpha(f.DC, rect(l, r.Top, x, r.Top+1), edge, alpha)
		f.Raster.FillAlpha(f.DC, rect(l, r.Bottom-1, x, r.Bottom), edge, alpha)
	}
	if y > t {
		f.Raster.FillAlpha(f.DC, rect(r.Left, t, r.Left+1, y), edge, alpha)
		f.Raster.FillAlpha(f.DC, rect(r.Right-1, t, r.Right, y), edge, alpha)
	}
}

// alphaRing composites only the rounded panel's one-pixel border in its four
// corner squares. outerCoverage minus innerCoverage excludes the fill area;
// straight border strips are painted separately by PanelAlpha.
func alphaRing(f *host.Frame, outer, inner gfx.Rect, outerRadius, innerRadius int32, color gfx.Color, alpha uint8) {
	type corner struct{ left, top int32 }
	corners := [4]corner{
		{outer.Left, outer.Top}, {outer.Right - outerRadius, outer.Top},
		{outer.Left, outer.Bottom - outerRadius}, {outer.Right - outerRadius, outer.Bottom - outerRadius},
	}
	f.Raster.WithMask(outerRadius, outerRadius, func(mask []byte) {
		for _, c := range corners {
			for row := int32(0); row < outerRadius; row++ {
				for col := int32(0); col < outerRadius; col++ {
					x, y := float64(c.left+col)+0.5, float64(c.top+row)+0.5
					oc := uint32(gfx.Coverage(gfx.RoundedRectDistance(outer, x, y, outerRadius)))
					ic := uint32(gfx.Coverage(gfx.RoundedRectDistance(inner, x, y, innerRadius)))
					var coverage uint32
					if oc > ic {
						coverage = oc - ic
					}
					mask[int(row)*int(outerRadius)+int(col)] = byte((coverage*uint32(alpha) + 127) / 255)
				}
			}
			f.Raster.Composite(f.DC, gfx.Point{X: c.left, Y: c.top}, mask, outerRadius, outerRadius, color, color)
		}
	})
}

type Style uint8

const (
	Selected Style = 1 << iota
	Primary
	Disabled
	Dropdown
	Loading
)

// Button registers a focusable command unless Disabled is set.
func Button(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, label string, style Style) host.State {
	var s host.State
	c := f.Theme
	fill, border, ink := c.CardSurface, c.Border, c.Text
	role := gfx.FontBody
	loading := style&Loading != 0
	if style&Disabled != 0 {
		fill, border, ink = c.Bar, c.SoftBorder, c.DisabledText
	} else if loading {
		if style&Primary != 0 {
			fill = gfx.Mix(c.Primary, c.CardSurface, 0.25)
			border, ink, role = fill, c.PrimaryText, gfx.FontBodyBold
		} else {
			fill, border, ink = c.CardSurface, c.Border, c.Muted
		}
	} else {
		s = f.Hit(id, cmd, r)
		f.Cursor(r, host.CursorHand)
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
	if loading {
		font := f.Fonts.Font(role)
		tw, _ := font.MeasureText(f.DC, label)
		sz := min(f.Px(14), max(f.Px(9), (r.Bottom-r.Top)-f.Px(12)))
		if sz < 1 {
			sz = f.Px(12)
		}
		start := (r.Left+r.Right)/2 - (sz+f.Px(6)+tw)/2
		start = max(start, r.Left+f.Px(4))
		cy := (r.Top + r.Bottom) / 2
		Spinner(f, rect(start, cy-sz/2, start+sz, cy+sz/2), ink)
		f.Text(rect(start+sz+f.Px(6), r.Top, r.Right, r.Bottom), role, ink, label, gfx.AlignLeft)
		return s
	}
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

// Link paints an accent-coloured inline action. Hover or focus shows a one
// pixel underline and a hand cursor; disabled links register no hit.
func Link(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, label string, disabled bool) host.State {
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return host.State{}
	}
	var s host.State
	if !disabled && id != 0 && cmd != 0 {
		s = f.Hit(id, cmd, r)
		f.Cursor(r, host.CursorHand)
	}
	c := f.Theme
	ink := c.AccentText
	if disabled {
		ink = c.DisabledText
	} else if s.Pressed {
		ink = c.AccentPressed
	} else if s.Hovered || s.Focused {
		ink = c.Accent
	}
	font := f.Fonts.Font(gfx.FontBody)
	w, line := font.MeasureText(f.DC, label)
	top := r.Top + max(0, (r.Bottom-r.Top-line)/2)
	f.Text(rect(r.Left, top, r.Right, top+line), gfx.FontBody, ink, label, gfx.AlignLeft)
	if !disabled && (s.Hovered || s.Focused) {
		u := min(w, r.Right-r.Left)
		if u > 0 {
			y := min(r.Bottom-1, top+line-1)
			if y >= r.Top {
				f.Fill(rect(r.Left, y, r.Left+u, y+1), ink)
			}
		}
	}
	return s
}

func buttonGroupFill(f *host.Frame, seg gfx.Rect, index, n int, radius int32, color gfx.Color) {
	if n == 1 {
		rounded(f, seg, radius, color)
		return
	}
	switch index {
	case 0:
		rounded(f, seg, radius, color)
		f.Fill(rect(seg.Left+radius, seg.Top, seg.Right, seg.Bottom), color)
	case n - 1:
		rounded(f, seg, radius, color)
		f.Fill(rect(seg.Left, seg.Top, seg.Right-radius, seg.Bottom), color)
	default:
		f.Fill(seg, color)
	}
}

// ButtonGroup draws compact connected segmented buttons with a shared outer
// rounded outline and one separator per boundary. Each command is a stable
// local key within group.
func ButtonGroup(f *host.Frame, group host.WidgetID, r gfx.Rect, items []Tab, active host.CommandID) {
	if f == nil || len(items) == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	c, px := f.Theme, f.Px
	radius := min(px(7), min((r.Right-r.Left)/2, (r.Bottom-r.Top)/2))
	rounded(f, r, radius, c.Border)
	inner := inset(r, 1)
	if inner.Right <= inner.Left || inner.Bottom <= inner.Top {
		return
	}
	rounded(f, inner, max(0, radius-1), c.CardSurface)
	n := int32(len(items))
	width := inner.Right - inner.Left
	innerRadius := max(0, radius-1)
	for i, item := range items {
		x0 := inner.Left + width*int32(i)/n
		x1 := inner.Left + width*int32(i+1)/n
		seg := rect(x0, inner.Top, x1, inner.Bottom)
		if seg.Right <= seg.Left {
			continue
		}
		var st host.State
		if item.Command != 0 {
			st = f.Hit(host.HashID(group, uint64(item.Command)), item.Command, seg)
			f.Cursor(seg, host.CursorHand)
		}
		isActive := active != 0 && item.Command == active
		var fill gfx.Color
		if isActive {
			fill = c.AccentSoft
		} else if st.Hovered || st.Focused {
			fill = c.Hover
		}
		if st.Pressed {
			fill = c.Pressed
		}
		if fill != 0 {
			buttonGroupFill(f, seg, i, int(n), innerRadius, fill)
		}
		role, ink := gfx.FontBody, c.Text
		if isActive || st.Hovered || st.Focused {
			role, ink = gfx.FontBodyBold, c.AccentText
		}
		f.Text(seg, role, ink, item.Label, gfx.AlignCenter)
	}
	for i := int32(1); i < n; i++ {
		x := inner.Left + width*i/n
		f.Fill(rect(x, inner.Top, x+1, inner.Bottom), c.Border)
	}
}
