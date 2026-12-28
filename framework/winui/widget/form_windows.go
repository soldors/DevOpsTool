package widget

import (
	"math"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// CheckBox registers the whole row. Toggle checked in the view's Activate.
func CheckBox(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, label string, checked, disabled bool) host.State {
	return choice(f, id, cmd, r, label, checked, disabled, checkBox)
}

// Radio draws a single option. The view owns the group's selection.
func Radio(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, label string, checked, disabled bool) host.State {
	return choice(f, id, cmd, r, label, checked, disabled, radio)
}

// Switch draws a toggle with its thumb on the right when checked.
func Switch(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, label string, checked, disabled bool) host.State {
	return choice(f, id, cmd, r, label, checked, disabled, toggle)
}

type choiceKind uint8

const (
	checkBox choiceKind = iota
	radio
	toggle
)

func choice(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, label string, checked, disabled bool, kind choiceKind) host.State {
	var s host.State
	if !disabled {
		s = f.Hit(id, cmd, r)
	}

	// Keep the indicator's aspect ratio when the row is too small for text.
	widthInRadii := int32(2)
	if kind == toggle {
		widthInRadii = 4
	}
	radius := min(f.Px(9), (r.Right-r.Left)/widthInRadii, (r.Bottom-r.Top)/2)
	if radius <= 0 {
		return s
	}
	center := gfx.Point{X: r.Left + radius, Y: r.Top + (r.Bottom-r.Top)/2}
	box := rect(r.Left, center.Y-radius, r.Left+widthInRadii*radius, center.Y+radius)

	c := f.Theme
	edge, fill, ink := c.Subtle, c.CardSurface, c.Text
	accent, mark := c.Accent, c.AccentOnFill
	switch {
	case disabled:
		edge, fill, ink = c.DisabledText, c.DisabledBg, c.DisabledText
		accent, mark = c.DisabledText, c.DisabledBg
	case s.Pressed:
		edge, fill, ink = c.AccentPressed, c.Pressed, c.AccentText
		accent = c.AccentPressed
	case s.Hovered || s.Focused:
		edge, fill, ink = c.Accent, c.AccentSoft, c.AccentText
		accent = c.AccentHover
	}
	if checked {
		edge, fill = accent, accent
	} else {
		mark = edge
	}

	switch kind {
	case checkBox:
		Panel(f, box, f.Px(4), edge, fill)
		if checked && radius >= 3 {
			f.Raster.Glyph(f.DC, box, gfx.GlyphCheck, mark)
		}
	case radio:
		f.Raster.Circle(f.DC, center, radius, edge, 0)
		if checked {
			f.Raster.Circle(f.DC, center, radius/2, mark, 0)
		} else {
			f.Raster.Circle(f.DC, center, radius-1, fill, 0)
		}
	case toggle:
		Panel(f, box, radius, edge, fill)
		if checked {
			center.X = box.Right - radius
		}
		f.Raster.Circle(f.DC, center, max(1, radius-f.Px(3)), mark, 0)
	}
	r.Left = box.Right + f.Px(8)
	f.Text(r, gfx.FontBody, ink, label, gfx.AlignLeft)
	return s
}

// Progress draws a horizontal bar. Fractions are clamped to [0, 1] and NaN
// leaves only the track visible.
func Progress(f *host.Frame, r gfx.Rect, fraction float64) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	radius := f.Px(4)
	rounded(f, r, radius, f.Theme.Border)
	if math.IsNaN(fraction) || fraction <= 0 {
		return
	}
	width := int64(r.Right) - int64(r.Left)
	filled := int64(math.Round(float64(width) * min(1, fraction)))
	r.Right = int32(int64(r.Left) + filled)
	rounded(f, r, radius, f.Theme.Accent)
}

// Select shows the first checked label or placeholder. In Activate, call
// OpenMenu(w, id, items) for the button command and update the selection for
// item commands. The host handles mouse capture and focus restoration.
func Select(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, items []MenuItem, placeholder string, disabled bool) host.State {
	label := placeholder
	selected, available := false, false
	for _, item := range items {
		if item.Checked && !selected {
			label, selected = item.Label, true
		}
		if !item.Disabled && item.Command != 0 {
			available = true
		}
		if selected && available {
			break
		}
	}
	style := Dropdown
	if disabled || !available {
		style |= Disabled
	}
	return Button(f, id, cmd, r, label, style)
}
