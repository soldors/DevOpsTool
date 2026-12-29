package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"math"
)

// Axis specifies the direction in which rectangles are placed.
type Axis uint8

const (
	Horizontal Axis = iota
	Vertical
)

// Track requests a logical minimum size and a share of extra space.
// A zero weight is fixed unless the combined minima exceed the viewport.
type Track struct {
	Min  int32
	Grow uint16
}

func span(b gfx.Rect, a Axis) (int32, int32) {
	if a == Vertical {
		return b.Top, b.Bottom
	}
	return b.Left, b.Right
}
func section(b gfx.Rect, a Axis, lo, hi int32) gfx.Rect {
	if a == Vertical {
		b.Top, b.Bottom = lo, hi
	} else {
		b.Left, b.Right = lo, hi
	}
	return b
}
func measure(f *host.Frame, n int32) int32 { return max(0, f.Px(min(32767, max(0, n)))) }

// Layout partitions b in physical pixels. gap and Track.Min are logical.
// Minima shrink proportionally if they cannot fit. Rounding is carried
// forward so the final flexible track consumes all remaining space.
// Pass the previous slice as dst to reuse storage.
func Layout(dst []gfx.Rect, f *host.Frame, b gfx.Rect, axis Axis, gap int32, tracks ...Track) []gfx.Rect {
	dst = dst[:0]
	if len(tracks) == 0 {
		return dst
	}
	if b.Right <= b.Left || b.Bottom <= b.Top {
		for range tracks {
			dst = append(dst, gfx.Rect{})
		}
		return dst
	}
	start, end := span(b, axis)
	room := int64(end) - int64(start)
	gapPx := int64(measure(f, gap))
	var minimum, weights int64
	for _, t := range tracks {
		minimum += int64(measure(f, t.Min))
		weights += int64(t.Grow)
	}
	// Drop spacing first, then shrink content.
	if n := int64(len(tracks) - 1); n > 0 {
		gapPx = min(gapPx, max(0, room-minimum)/n)
		room -= n * gapPx
	}
	extra := max(int64(0), room-minimum)
	x := int64(start)
	for _, t := range tracks {
		size := int64(measure(f, t.Min))
		if minimum > room {
			part := room * size / minimum
			minimum -= size
			room -= part
			size = part
		} else if t.Grow != 0 {
			part := extra * int64(t.Grow) / weights
			size += part
			extra -= part
			weights -= int64(t.Grow)
		}
		dst = append(dst, section(b, axis, int32(x), int32(x+size)))
		x += size + gapPx
	}
	return dst
}

// Split owns a divider. Fraction is the first panel's share excluding the
// grip (default 1/2). Limits are logical pixels. One instance per divider.
type Split struct {
	Fraction                      float64
	MinFirst, MinSecond           int32
	axis                          Axis
	origin, length, first, lo, hi int32
	grab                          int64
}

func (s *Split) geometry(f *host.Frame, b gfx.Rect, a Axis) (gfx.Rect, gfx.Rect, gfx.Rect) {
	start, end := span(b, a)
	s.axis = a
	s.origin = start
	s.length = 0
	if b.Right <= b.Left || b.Bottom <= b.Top {
		return gfx.Rect{}, gfx.Rect{}, gfx.Rect{}
	}
	grip := min(end-start, max(1, f.Px(10)))
	s.length = end - start - grip
	// Keep both sides reachable when a drag runs beyond the window.
	left, right := max(1, measure(f, s.MinFirst)), max(1, measure(f, s.MinSecond))
	if left+right > s.length {
		left = int32(int64(left) * int64(s.length) / int64(left+right))
		right = s.length - left
	}
	s.lo, s.hi = left, s.length-right
	k := s.Fraction
	if math.IsNaN(k) || k <= 0 || k >= 1 {
		k = 0.5
	}
	s.first = max(s.lo, min(s.hi, int32(math.Round(k*float64(s.length)))))
	x := start + s.first
	return section(b, a, start, x), section(b, a, x, x+grip), section(b, a, x+grip, end)
}

// Draw returns the two content rectangles. Forward the grip command to
// Drag. Keyboard activation may reset Fraction to the preferred position.
func (s *Split) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect, a Axis) (gfx.Rect, gfx.Rect) {
	left, grip, right := s.geometry(f, b, a)
	if grip.Right <= grip.Left || grip.Bottom <= grip.Top {
		return left, right
	}
	color := f.Theme.PaneDivider
	if s.lo < s.hi {
		st := f.Hit(id, cmd, grip)
		cur := host.CursorSizeWE
		if a == Vertical {
			cur = host.CursorSizeNS
		}
		f.Cursor(grip, cur)
		if st.Hovered || st.Focused || st.Pressed {
			color = f.Theme.PaneDividerHover
		}
	}
	lo, hi := span(grip, a)
	mid := lo + (hi-lo)/2
	f.Fill(section(grip, a, mid, min(hi, mid+max(1, f.Px(1)))), color)
	return left, right
}

// Drag preserves the cursor's original offset inside the grip.
func (s *Split) Drag(p gfx.Point, start bool) bool {
	if s.length <= 0 || s.lo >= s.hi {
		return false
	}
	x := p.X
	if s.axis == Vertical {
		x = p.Y
	}
	v := int64(x) - int64(s.origin)
	if start {
		s.grab = v - int64(s.first)
		return true
	}
	size := max(int64(s.lo), min(v-s.grab, int64(s.hi)))
	s.Fraction = float64(size) / float64(s.length)
	return true
}
