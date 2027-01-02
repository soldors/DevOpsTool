package widget

// Non-color-only visual cues for high-contrast accessibility.

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// HighContrastFocusFrame draws a border/focus/error frame using current semantic
// theme colors with geometry thickness differences so focus, selection and error
// cues are distinguishable even without hue perception:
//   - focused: 2px (DIP-scaled, min 2 physical px) outer frame + inner corner ticks;
//   - selected (not focused): thick leading edge bar (>= 3 DIP px) + 1px frame;
//   - hasError: thick frame + small square corner badge in Danger color;
//   - normal: 1 physical px Border outline.
//
// All rects are physical client pixels. Draws no text or values.
func HighContrastFocusFrame(f *host.Frame, r gfx.Rect, focused, selected, hasError bool) {
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	px := f.Px
	c := f.Theme
	fillFrame := func(thickness int32, col gfx.Color) {
		if thickness < 1 {
			thickness = 1
		}
		if r.Right-r.Left <= 2*thickness || r.Bottom-r.Top <= 2*thickness {
			return
		}
		f.Fill(rect(r.Left, r.Top, r.Right, r.Top+thickness), col)
		f.Fill(rect(r.Left, r.Bottom-thickness, r.Right, r.Bottom), col)
		f.Fill(rect(r.Left, r.Top, r.Left+thickness, r.Bottom), col)
		f.Fill(rect(r.Right-thickness, r.Top, r.Right, r.Bottom), col)
	}
	switch {
	case hasError:
		t := max(int32(2), px(2))
		fillFrame(t, c.Danger)
		// Non-color square badge in top-left corner to distinguish error state geometrically.
		s := max(int32(4), px(6))
		f.Fill(rect(r.Left+t, r.Top+t, r.Left+t+s, r.Top+t+s), c.Danger)
	case focused:
		t := max(int32(2), px(2))
		fillFrame(t, c.Accent)
		// Four inner contrast ticks give a distinct dashed/corner pattern from selection.
		g := t + max(int32(1), px(2))
		l := max(int32(4), px(6))
		f.Fill(rect(r.Left+g, r.Top+g, r.Left+g+l, r.Top+g+max(int32(1), px(1))), c.Accent)
		f.Fill(rect(r.Left+g, r.Top+g, r.Left+g+max(int32(1), px(1)), r.Top+g+l), c.Accent)
	case selected:
		fillFrame(1, c.Accent)
		bar := max(int32(3), px(4))
		f.Fill(rect(r.Left+1, r.Top+1, min(r.Right-1, r.Left+1+bar), r.Bottom-1), c.Accent)
	default:
		fillFrame(1, c.Border)
	}
}
