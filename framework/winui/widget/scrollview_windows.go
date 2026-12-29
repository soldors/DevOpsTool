package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// ScrollView owns the vertical offset and scrollbar geometry of one scrolling
// area. Keep one value for the lifetime of that area.
type ScrollView struct {
	Offset   int32
	bar      ScrollBar
	view     gfx.Rect
	contentH int32
	wheel    int
}

func (s *ScrollView) viewHeight() int32 {
	h := s.view.Bottom - s.view.Top
	if h < 0 {
		return 0
	}
	return h
}

func (s *ScrollView) maxOffset() int32 {
	h := s.contentH - s.viewHeight()
	if h < 0 {
		return 0
	}
	return h
}

func (s *ScrollView) setOffset(offset int32) {
	s.Offset = max(0, min(offset, s.maxOffset()))
}

// Draw lays out a vertical viewport inside r. contentHeight is the full
// logical height of body's content; body receives a translated content rect
// and the visible viewport to pass to TextFieldIn / ComboBox.Draw / Edit.
// When content is taller than r the right f.Px(12) column is its scrollbar.
func (s *ScrollView) Draw(f *host.Frame, id host.WidgetID, barCmd host.CommandID, r gfx.Rect, contentHeight int32, body func(content, viewport gfx.Rect)) {
	if s == nil || f == nil {
		return
	}
	if contentHeight < 0 {
		contentHeight = 0
	}
	s.contentH = contentHeight
	view := r
	if contentHeight > r.Bottom-r.Top {
		view.Right = max(r.Left, r.Right-f.Px(12))
	}
	s.view = view
	s.setOffset(s.Offset)
	content := gfx.Rect{
		Left: view.Left, Top: view.Top - s.Offset,
		Right: view.Right, Bottom: view.Top - s.Offset + contentHeight,
	}
	if body != nil {
		f.WithClip(view, func() { body(content, view) })
	}
	if contentHeight > view.Bottom-view.Top {
		track := gfx.Rect{Left: view.Right, Top: view.Top, Right: r.Right, Bottom: view.Bottom}
		s.bar.Draw(f, id, barCmd, track, int(contentHeight), int(view.Bottom-view.Top), int(s.Offset))
	} else {
		s.bar = ScrollBar{}
	}
}

func pointIn(r gfx.Rect, p gfx.Point) bool {
	return r.Left <= p.X && p.X < r.Right && r.Top <= p.Y && p.Y < r.Bottom
}

// Wheel accumulates Windows wheel units (120 per notch), keeps the remainder,
// and changes Offset by stepPx per whole notch. It returns true only when the
// clamped offset changed.
func (s *ScrollView) Wheel(pt gfx.Point, delta int, stepPx int32) bool {
	if s == nil || delta == 0 || !pointIn(s.view, pt) {
		return false
	}
	s.wheel += delta
	steps := s.wheel / 120
	if steps == 0 {
		return false
	}
	s.wheel -= steps * 120
	if stepPx <= 0 {
		stepPx = 48
	}
	old := s.Offset
	next := int64(old) - int64(steps)*int64(stepPx)
	if next < 0 {
		next = 0
	}
	if next > int64(s.maxOffset()) {
		next = int64(s.maxOffset())
	}
	s.Offset = int32(next)
	return s.Offset != old
}

// Drag forwards a captured pointer position to the internal ScrollBar and
// returns whether the clamped Offset changed.
func (s *ScrollView) Drag(y int32, start bool) bool {
	if s == nil {
		return false
	}
	old := s.Offset
	next := s.bar.Drag(y, start)
	if next < 0 {
		next = 0
	}
	if max := int(s.maxOffset()); next > max {
		next = max
	}
	s.Offset = int32(next)
	return s.Offset != old
}

// EnsureVisible scrolls the smallest amount needed to make an item fully
// visible. itemTop/itemBottom are relative to content.Top.
func (s *ScrollView) EnsureVisible(itemTop, itemBottom int32) {
	if s == nil {
		return
	}
	h := s.viewHeight()
	if h <= 0 {
		return
	}
	if itemBottom < itemTop {
		itemTop, itemBottom = itemBottom, itemTop
	}
	off := s.Offset
	if itemBottom-itemTop >= h {
		off = itemTop
	} else {
		if itemTop < off {
			off = itemTop
		}
		if itemBottom > off+h {
			off = itemBottom - h
		}
	}
	s.setOffset(off)
}

// TextFieldIn is TextField with an explicit outer viewport. Use the viewport
// passed by ScrollView.Draw as body's second argument; the native edit and its
// shell are clipped to the intersection and hide automatically when outside.
func TextFieldIn(f *host.Frame, id host.WidgetID, e *host.Edit, r, viewport gfx.Rect) (host.State, error) {
	return textField(f, id, e, r, viewport)
}
