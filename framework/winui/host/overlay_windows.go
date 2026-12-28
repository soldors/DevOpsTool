package host

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

// Overlay paints one opaque rectangular popup inside the owner's client
// area. Return its bounds, or an empty rectangle to dismiss. Register only
// actionable rows via Hit. Selection goes to View.Activate after dismissal.
type Overlay interface {
	DrawOverlay(f *Frame, anchor gfx.Rect) gfx.Rect
}

// OverlayFocus optionally selects the command to focus on opening.
// Zero or a missing command falls back to the first enabled row.
type OverlayFocus interface {
	InitialCommand() CommandID
}

// OverlayNavigator lets a long overlay reveal commands outside the current
// frame. Direction is -1 or +1. From an edge (Home/End), current is zero.
// Return zero to use the usual navigation over this frame's hit regions.
type OverlayNavigator interface {
	Navigate(current CommandID, direction int) CommandID
}

type overlayState struct {
	view    Overlay
	anchor  target
	bounds  gfx.Rect
	initial CommandID
	wheel   int
}

// OpenOverlay binds the popup to a visible command in the last frame.
// A window has one popup at a time. Never open one from inside Draw.
func (w *Window) OpenOverlay(id WidgetID, view Overlay) bool {
	if id == 0 || view == nil || w.hwnd == 0 || w.dialog != nil || w.choosingFile || w.overlay.view != nil {
		return false
	}
	for _, r := range w.input.regions {
		if r.who.id != id || r.who.command == 0 {
			continue
		}
		w.cancelPress()
		if win32.Active() == w.hwnd {
			win32.SetFocus(w.hwnd)
		}
		w.overlay = overlayState{view: view, anchor: r.who}
		if v, ok := view.(OverlayFocus); ok {
			w.overlay.initial = v.InitialCommand()
		}
		w.input.focus = target{}
		w.input.regions = w.input.regions[:0]
		win32.Capture(w.hwnd)
		w.Invalidate()
		return true
	}
	return false
}

// CloseOverlay restores keyboard navigation to the opener without activating
// the underlying control. Capture changes can synchronously reenter dispatch.
func (w *Window) CloseOverlay() {
	if w.overlay.view == nil {
		return
	}
	w.input.focus = w.overlay.anchor
	w.overlay = overlayState{}
	w.input.regions = w.input.regions[:0]
	w.input.pressed = target{}
	win32.ReleaseCapture(w.hwnd)
	w.Invalidate()
}

func (w *Window) drawOverlay(f *Frame) {
	s, o := &w.input, &w.overlay
	i := s.index(o.anchor)
	if i < 0 {
		w.CloseOverlay()
		return
	}
	r := s.regions[i].rect
	s.regions = s.regions[:0]
	f.Inside = s.inside
	f.PushID(uint64(o.anchor.id))
	o.bounds = intersect(f.Bounds, o.view.DrawOverlay(f, r))
	o.initial = 0
	f.PopID()
	if o.bounds.Left >= o.bounds.Right || o.bounds.Top >= o.bounds.Bottom {
		w.CloseOverlay()
		return
	}
	if len(s.regions) > 0 && s.index(s.focus) < 0 {
		s.focus = s.regions[0].who
		w.Invalidate()
	}
}

func (w *Window) overlayKey(key, flags uintptr) {
	s := &w.input
	switch key {
	case 9, 27: // Tab, Escape
		w.CloseOverlay()
	case 38, 40, 36, 35: // Up, Down, Home, End
		if nav, ok := w.overlay.view.(OverlayNavigator); ok {
			current, dir := s.focus.command, 1
			if key == 36 || key == 35 {
				current = 0
			}
			if key == 38 || key == 35 {
				dir = -1
			}
			if cmd := nav.Navigate(current, dir); cmd != 0 {
				s.focus = target{}
				w.overlay.initial = cmd
				w.Invalidate()
				return
			}
		}
		if key == 36 || key == 35 {
			s.focus = target{}
		}
		s.tab(key == 38 || key == 35)
		w.Invalidate()
	case 13, 32:
		if flags&(1<<30) == 0 && s.focus.command != 0 {
			w.activate(s.focus)
		}
	}
}

// Coalesce wheel steps into a single redraw. Consecutive wheel messages
// may arrive before the first invalidation has been painted.
func (w *Window) overlayWheel(delta int) {
	o := &w.overlay
	nav, ok := o.view.(OverlayNavigator)
	if !ok {
		return
	}
	o.wheel += delta
	steps := o.wheel / 120
	o.wheel %= 120
	dir := 1
	if steps > 0 {
		dir = -1
	} else {
		steps = -steps
	}
	current := w.input.focus.command
	if current == 0 {
		current = o.initial
	}
	for range steps {
		next := nav.Navigate(current, dir)
		if next == 0 {
			break
		}
		current = next
		w.input.focus = target{}
		o.initial = next
	}
	if steps != 0 {
		w.Invalidate()
	}
}
