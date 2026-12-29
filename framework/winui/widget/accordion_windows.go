package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// Section is the state and labels of one collapsible group header.
type Section struct {
	Command  host.CommandID
	Title    string
	Summary  string
	Expanded bool
}

// SectionHeader paints a clickable collapsible header with a crisp chevron
// glyph and optional trailing summary. The caller flips Expanded in Activate.
func SectionHeader(f *host.Frame, id host.WidgetID, s Section, r gfx.Rect) host.State {
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return host.State{}
	}
	c := f.Theme
	var st host.State
	if s.Command != 0 && id != 0 {
		st = f.Hit(id, s.Command, r)
		f.Cursor(r, host.CursorHand)
	}
	fill, border := c.CardSurface, c.Border
	if st.Hovered || st.Focused {
		fill, border = c.Hover, c.BorderStrong
	}
	if st.Pressed {
		fill = c.Pressed
	}
	Panel(f, r, f.Px(6), border, fill)
	size := min(f.Px(8), max(f.Px(4), (r.Bottom-r.Top)/4))
	cx := r.Left + f.Px(18)
	cy := (r.Top + r.Bottom) / 2
	icon := rect(cx-size, cy-size, cx+size, cy+size)
	if s.Expanded {
		f.Raster.Glyph(f.DC, icon, gfx.GlyphChevronDown, c.AccentText)
	} else {
		f.Raster.Glyph(f.DC, icon, gfx.GlyphChevronRight, c.AccentText)
	}
	textLeft, textRight := r.Left+f.Px(34), r.Right-f.Px(12)
	if s.Summary != "" {
		sw, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, s.Summary)
		textRight = min(textRight, r.Right-f.Px(12)-sw-f.Px(8))
		f.Text(rect(textRight+f.Px(8), r.Top, r.Right-f.Px(12), r.Bottom), gfx.FontSub, c.Muted, s.Summary, gfx.AlignRight)
	}
	if textRight > textLeft {
		f.Text(rect(textLeft, r.Top, textRight, r.Bottom), gfx.FontBodyBold, c.Text, s.Title, gfx.AlignLeft)
	}
	return st
}
