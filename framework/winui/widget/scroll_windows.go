package widget

import (
	"math"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// ScrollBar holds geometry for a vertical thumb. Row storage, paging and
// wheel policy belong to the caller. Use one instance per scrolling area.
type ScrollBar struct {
	top, travel, thumb, length, grab int32
	limit, offset                    int
}

func (s *ScrollBar) layout(track gfx.Rect, total, visible, offset int, minSize int32) bool {
	h := track.Bottom - track.Top
	if total <= visible || visible <= 0 || h <= minSize || track.Right <= track.Left {
		*s = ScrollBar{}
		return false
	}
	s.limit = total - visible
	s.top = track.Top
	s.length = max(minSize, min(h-1, int32(math.Round(float64(h)*float64(visible)/float64(total)))))
	s.travel = h - s.length
	s.offset = max(0, min(offset, s.limit))
	s.thumb = s.top + int32(math.Round(float64(s.travel)*float64(s.offset)/float64(s.limit)))
	return true
}

func (s *ScrollBar) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, track gfx.Rect, total, visible, offset int) {
	if !s.layout(track, total, visible, offset, f.Px(22)) {
		return
	}
	// A commandless view still shows its position, without a hit or Tab stop.
	var st host.State
	if cmd != 0 {
		st = f.Hit(id, cmd, track)
	}
	w := min(track.Right-track.Left, f.Px(5))
	ink := f.Theme.BorderStrong
	if st.Hovered || st.Focused || st.Pressed {
		ink = f.Theme.Accent
		w = min(track.Right-track.Left, f.Px(7))
	}
	x := (track.Right + track.Left - w) / 2
	rounded(f, rect(x, s.thumb, x+w, s.thumb+s.length), w/2, ink)
}

// Drag maps a captured pointer to a clamped offset. Clicking the track
// jumps to the pointer. Grabbing the thumb preserves the in-thumb offset.
func (s *ScrollBar) Drag(y int32, start bool) int {
	if s.travel <= 0 {
		return 0
	}
	if start {
		s.grab = y - s.thumb
		if s.grab < 0 || s.grab >= s.length {
			s.grab = s.length / 2
		}
	}
	dy := y - s.top - s.grab
	// Many rows can share a single pixel. A stationary thumb must never
	// snap the view to another row just from rounding the inverse mapping.
	if dy == s.thumb-s.top {
		return s.offset
	}
	if dy <= 0 {
		return 0
	}
	if dy >= s.travel {
		return s.limit
	}
	return int(math.Round(float64(dy) * float64(s.limit) / float64(s.travel)))
}
