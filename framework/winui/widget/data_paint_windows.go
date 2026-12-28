package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// Headers and cells share the same horizontal text margins. The caller
// supplies visible rectangles and owns all hit testing.
func dataTextRect(f *host.Frame, r gfx.Rect) gfx.Rect {
	pad := f.Px(8)
	if r.Right <= r.Left || r.Bottom <= r.Top || r.Right-r.Left <= 2*pad {
		return gfx.Rect{}
	}
	r.Left += pad
	r.Right -= pad
	return r
}

func paintDataHeader(f *host.Frame, r gfx.Rect, label string, align gfx.Alignment, state host.State, sortDir int) {
	c := f.Theme
	fill, ink := c.Bar, c.Muted
	if state.Hovered || state.Focused {
		fill, ink = c.Hover, c.AccentText
	}
	f.Fill(r, fill)
	r = dataTextRect(f, r)
	if r == (gfx.Rect{}) {
		return
	}
	if sortDir == -1 || sortDir == 1 {
		ink = c.AccentText
		arrow := "↑"
		if sortDir < 0 {
			arrow = "↓"
		}
		// Keep the direction visible even when the title needs an ellipsis.
		width, _ := f.Fonts.Font(gfx.FontBodyBold).MeasureText(f.DC, arrow)
		f.Text(r, gfx.FontBodyBold, ink, arrow, gfx.AlignRight)
		r.Right -= width + f.Px(4)
	}
	f.Text(r, gfx.FontBodyBold, ink, label, align)
}

func paintDataRow(f *host.Frame, r gfx.Rect, odd, selected bool, state host.State) {
	c := f.Theme
	fill := c.CardSurface
	switch {
	case selected || state.Focused:
		fill = c.AccentSoft
	case state.Hovered:
		fill = c.Hover
	case odd:
		fill = c.Stripe
	}
	f.Fill(r, fill)
}

func paintDataCell(f *host.Frame, r gfx.Rect, value string, align gfx.Alignment, muted bool) {
	ink := f.Theme.Text
	if muted {
		ink = f.Theme.Muted
	}
	f.Text(dataTextRect(f, r), gfx.FontTable, ink, value, align)
}

func paintTreeNode(f *host.Frame, r gfx.Rect, label string, depth int, expandable, expanded, selected bool, state host.State) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	paintDataRow(f, r, false, selected, state)
	pad, step, slot := f.Px(6), f.Px(16), f.Px(18)
	// Bound depth before narrowing it or multiplying by the physical step.
	width := r.Right - r.Left
	if step <= 0 || width < pad+slot || r.Bottom-r.Top < f.Px(8) {
		return
	}
	if depth < 0 || depth > int((width-pad-slot)/step) {
		return
	}
	r.Left += pad + int32(depth)*step
	ink, icon := f.Theme.Text, f.Theme.Muted
	if selected || state.Focused {
		ink, icon = f.Theme.AccentText, f.Theme.AccentText
	}
	if expandable {
		glyph := gfx.GlyphChevronRight
		if expanded {
			glyph = gfx.GlyphChevronDown
		}
		f.Raster.Glyph(f.DC, rect(r.Left, r.Top, r.Left+slot, r.Bottom), glyph, icon)
	}
	r.Left += slot
	f.Text(r, gfx.FontBody, ink, label, gfx.AlignLeft)
}
