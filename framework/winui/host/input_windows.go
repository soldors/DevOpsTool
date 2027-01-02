package host

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

type State struct{ Hovered, Pressed, Focused bool }

// Activation describes the current View.Activate call. Point is in client pixels.
type Activation struct {
	Point                        gfx.Point
	Pointer, Double, Ctrl, Shift bool
}

// Activation returns zero outside command dispatch.
func (w *Window) Activation() Activation { return w.input.activation }

// KeyDownView optionally handles virtual keys sent to the custom client area.
// An open overlay or a focused native edit has priority. Return true to
// consume the key and request a repaint.
type KeyDownView interface {
	KeyDown(*Window, uint32) bool
}

// KeyEvent describes one key press routed to a KeyView. Key is a Win32
// virtual-key code; Repeat is true for an auto-repeated key-down.
type KeyEvent struct {
	Key                      uint32
	Ctrl, Shift, Alt, Repeat bool
}

// KeyView handles shortcuts and navigation keys not consumed by overlays or
// focused native edits. Return true when handled.
type KeyView interface {
	Key(*Window, KeyEvent) bool
}

// CopyView handles Ctrl+C on a focused custom control. Native edits handle
// their own shortcuts. The view decides what to pass to Window.CopyText.
type CopyView interface {
	Copy(*Window, WidgetID, CommandID)
}

// CloseView intercepts user-initiated window close (caption x, Alt+F4,
// WM_CLOSE). Return false to keep the window open. Window.Close bypasses it.
type CloseView interface {
	CanClose(*Window) bool
}

// DropView receives files dropped from Explorer onto the window.
// Point is in physical client pixels.
type DropView interface {
	Drop(*Window, []string, gfx.Point)
}

type Cursor = win32.Cursor

const (
	CursorArrow  Cursor = win32.CursorArrow
	CursorHand   Cursor = win32.CursorHand
	CursorIBeam  Cursor = win32.CursorIBeam
	CursorSizeWE Cursor = win32.CursorSizeWE
	CursorSizeNS Cursor = win32.CursorSizeNS
)

// DragView optionally claims a command on pointer down (start=true).
// A claimed drag receives moves and the final position instead of Activate.
// Capture loss simply ends delivery. Reset drag state on each new start.
type DragView interface {
	Drag(WidgetID, CommandID, gfx.Point, bool) bool
}

// DragPressView is an opt-in drag protocol that receives the window alongside
// the legacy DragView callbacks. It lets a view read PressInfo and DragOwner
// without changing the original DragView contract; when implemented it
// replaces DragView for all drag callbacks on that view. The host still uses
// the same capture/claim/release routing: returning false on start leaves the
// normal same-target release path to deliver Activate once.
type DragPressView interface {
	DragPress(*Window, WidgetID, CommandID, gfx.Point, bool) bool
}

// HoverDamageView optionally narrows repaint work for pointer movement inside
// the client area. HoverDamage receives the previous and new physical client
// points and returns a rectangle containing every visual that may change, not
// just hit-testing bounds. Returning false requests a full repaint. Returning
// true with an empty rectangle asserts that this view's pixels, hit regions
// and cursor zones are unchanged by the move; any non-empty rectangle is
// clipped to the client with an antialias fringe and repainted through the
// normal frame path (hits, focus, children, UIA, cursors and timers still run).
//
// Entering or leaving the client, moving through the host-drawn title strip,
// crossing a mounted native child, dragging or pressing, overlays, dialogs,
// file dialogs and any full invalidation remain conservative full repaints.
type HoverDamageView interface {
	HoverDamage(from, to gfx.Point) (gfx.Rect, bool)
}

// PressInfo is read-only state for the pointer press in progress. It is valid
// during a mouse-down/double-click drag callback and while the button is held;
// outside that lifetime all fields are zero. Double is the system-generated
// double-click classification, never a caller-invented time threshold.
type PressInfo struct {
	Widget  WidgetID
	Command CommandID
	Point   gfx.Point
	Pointer bool
	Double  bool
	Ctrl    bool
	Shift   bool
}

type caption uint8

const (
	minButton caption = iota + 1
	maxButton
	closeButton
)

type target struct {
	id      WidgetID
	command CommandID
	caption caption
}
type region struct {
	who  target
	rect gfx.Rect
}
type cursorRegion struct {
	r gfx.Rect
	c Cursor
}
type inputState struct {
	point                                                 gfx.Point
	inside, tracking                                      bool
	blocked                                               bool
	dragging                                              bool
	double                                                bool
	activation                                            Activation
	regions                                               []region
	cursors                                               []cursorRegion
	ids                                                   map[WidgetID]struct{}
	pressed, focus                                        target
	dragCursor                                            Cursor
	pressCtrl                                             bool
	pressShift                                            bool
	shortcuts                                             ShortcutTable
	sessionSuspended                                      bool
	sessionLocked, sessionDisconnected, sessionRegistered bool
	sessionSavedFocus                                     target
	hc                                                    hcWindowState
}

func contains(r gfx.Rect, p gfx.Point) bool {
	return r.Left <= p.X && p.X < r.Right && r.Top <= p.Y && p.Y < r.Bottom
}
func mousePoint(lp uintptr) gfx.Point {
	return gfx.Point{X: int32(int16(lp)), Y: int32(int16(lp >> 16))}
}

func (s *inputState) begin() {
	s.regions = s.regions[:0]
	s.cursors = s.cursors[:0]
	if s.ids == nil {
		s.ids = make(map[WidgetID]struct{})
	} else {
		clear(s.ids)
	}
}

func (s *inputState) cursorAt(p gfx.Point) Cursor {
	for i := len(s.cursors) - 1; i >= 0; i-- {
		if contains(s.cursors[i].r, p) {
			return s.cursors[i].c
		}
	}
	return CursorArrow
}

func (w *Window) applyCursor() {
	p := w.input.point
	if !w.input.inside && p == (gfx.Point{}) {
		if screen, ok := win32.CursorPosition(); ok {
			p = win32.ClientPoint(w.hwnd, screen)
		}
	}
	c := w.input.cursorAt(p)
	if w.input.dragging {
		c = w.input.dragCursor
	}
	win32.SetCursor(c)
}
func (s *inputState) add(t target, r gfx.Rect) State {
	s.regions = append(s.regions, region{t, r})
	if s.blocked {
		return State{}
	}
	return State{Hovered: s.inside && contains(r, s.point), Pressed: s.pressed == t, Focused: s.focus == t}
}

func (s *inputState) index(t target) int {
	for i, v := range s.regions {
		if v.who == t {
			return i
		}
	}
	return -1
}
func (w *Window) finishInput() {
	s := &w.input
	if s.focus.id != 0 && s.index(s.focus) < 0 {
		s.focus = target{}
	}
	if s.pressed != (target{}) && s.index(s.pressed) < 0 {
		w.cancelPress()
	}
}
func (s *inputState) at(p gfx.Point) target {
	for i := len(s.regions) - 1; i >= 0; i-- {
		if contains(s.regions[i].rect, p) {
			return s.regions[i].who
		}
	}
	return target{}
}
func (s *inputState) tab(back bool) {
	n := len(s.regions)
	i := s.index(s.focus)
	if back && i < 0 {
		i = 0
	}
	for range n {
		if back {
			i = (i + n - 1) % n
		} else {
			i = (i + 1) % n
		}
		if t := s.regions[i].who; t.id != 0 {
			s.focus = t
			return
		}
	}
}

func (w *Window) resetLayout() {
	w.CloseOverlay()
	s := &w.input
	s.regions = s.regions[:0]
	s.inside = false
	w.cancelPress()
}

func (w *Window) cancelPress() {
	w.input.dragging = false
	w.input.pressCtrl = false
	w.input.pressShift = false
	if w.input.pressed != (target{}) {
		w.input.pressed = target{}
		if w.overlay.view == nil {
			win32.ReleaseCapture(w.hwnd)
		}
		w.Invalidate()
	}
}

// PressInfo returns read-only information about the pointer press currently
// held by this window. It is zero when no press is active, while an overlay,
// modal child or file dialog owns input, or after the button was released.
func (w *Window) PressInfo() PressInfo {
	if w == nil {
		return PressInfo{}
	}
	s := &w.input
	if s.blocked || w.overlay.view != nil || w.dialog != nil || w.choosingFile ||
		(s.pressed == (target{}) && !s.dragging) {
		return PressInfo{}
	}
	return PressInfo{
		Widget: s.pressed.id, Command: s.pressed.command, Point: s.point,
		Pointer: true, Double: s.double, Ctrl: s.pressCtrl, Shift: s.pressShift,
	}
}

// DragOwner returns the widget and command currently owning the pointer drag.
// A released button, capture loss, focus loss, overlay, modal child or close
// clears the owner. The legacy DragView final release callback runs after the
// press is cancelled, so DragOwner is zero during that final callback.
func (w *Window) DragOwner() (WidgetID, CommandID, bool) {
	if w == nil {
		return 0, 0, false
	}
	s := &w.input
	if !s.dragging || s.pressed == (target{}) || s.blocked ||
		w.overlay.view != nil || w.dialog != nil || w.choosingFile {
		return 0, 0, false
	}
	return s.pressed.id, s.pressed.command, true
}

// PressInfo exposes the same read-only press state to a Draw callback so a
// virtual control can stop time-driven drag work after capture/focus loss,
// overlay/modal activation or source changes without retaining Frame/Window.
func (f *Frame) PressInfo() PressInfo {
	if f == nil || f.window == nil || f.input == nil || f.input.blocked {
		return PressInfo{}
	}
	return f.window.PressInfo()
}

// DragOwner exposes the active drag target to Draw. It is zero when the
// window has no live drag ownership (including overlay/modal/file dialog).
func (f *Frame) DragOwner() (WidgetID, CommandID, bool) {
	if f == nil || f.window == nil || f.input == nil || f.input.blocked {
		return 0, 0, false
	}
	return f.window.DragOwner()
}

// HT codes let Windows handle the native move/size loop, snapping and
// caption double-click. Use signed coordinates on monitors left of primary.
func (w *Window) nonClient(p gfx.Point, b gfx.Rect, zoomed bool) uintptr {
	if w.modal() {
		if p.Y < w.px(38) && p.X < b.Right-w.px(44) {
			return 2
		}
		return 1
	}
	if !zoomed {
		edge := w.px(5)
		l, r := p.X < edge, p.X >= b.Right-edge
		t, bottom := p.Y < edge, p.Y >= b.Bottom-edge
		switch {
		case t && l:
			return 13
		case t && r:
			return 14
		case bottom && l:
			return 16
		case bottom && r:
			return 17
		case l:
			return 10
		case r:
			return 11
		case t:
			return 12
		case bottom:
			return 15
		}
	}
	if p.Y < w.px(38) && p.X < b.Right-3*w.px(44) {
		return 2
	}
	return 1
}

func (w *Window) activate(t target) {
	w.activateWith(t, Activation{})
}

func (w *Window) requestUserClose() {
	if w == nil || w.hwnd == 0 || w.choosingFile || w.dialog != nil {
		return
	}
	if v, ok := w.view.(CloseView); ok && !v.CanClose(w) {
		return
	}
	w.Close()
}

func (w *Window) activateWith(t target, a Activation) {
	w.CloseOverlay()
	switch t.caption {
	case closeButton:
		w.requestUserClose()
	case minButton:
		win32.Show(w.hwnd, 6)
	case maxButton:
		if win32.Zoomed(w.hwnd) {
			win32.Show(w.hwnd, 9)
		} else {
			win32.Show(w.hwnd, 3)
		}
	default:
		if t.id != 0 {
			prev := w.input.activation
			w.input.activation = a
			defer func() { w.input.activation = prev }()
			w.view.Activate(w, t.id, t.command)
		}
	}
	w.Invalidate()
}

func (w *Window) handleInput(msg, wp, lp uintptr) bool {
	s := &w.input
	switch msg {
	case wmLeave:
		s.inside, s.tracking = false, false
	case wmMoveMouse, wmDown, wmDouble, wmUp:
		prevPoint, prevInside := s.point, s.inside
		s.point = mousePoint(lp)
		s.inside = contains(win32.Client(w.hwnd), s.point)
		if !s.tracking {
			s.tracking = win32.WatchLeave(w.hwnd)
		}
		if msg == wmMoveMouse && s.dragging {
			switch v := w.view.(type) {
			case DragPressView:
				v.DragPress(w, s.pressed.id, s.pressed.command, s.point, false)
			case DragView:
				v.Drag(s.pressed.id, s.pressed.command, s.point, false)
			}
		}
		if msg == wmMoveMouse && w.overlay.view != nil {
			if hit := s.at(s.point); hit.command != 0 {
				s.focus = hit
			}
		}
		if msg != wmMoveMouse {
			// Apply any pending layout before testing a click.
			win32.Update(w.hwnd)
			hit := s.at(s.point)
			if msg == wmDown || msg == wmDouble {
				if w.overlay.view != nil && !contains(w.overlay.bounds, s.point) {
					w.CloseOverlay()
					return true
				}
				s.pressed = hit
				s.double = msg == wmDouble
				s.pressCtrl = wp&8 != 0
				s.pressShift = wp&4 != 0
				if hit.id != 0 {
					s.focus = hit
				}
				if hit != (target{}) && w.overlay.view == nil {
					win32.Capture(w.hwnd)
				}
				if hit.command != 0 && w.overlay.view == nil {
					switch v := w.view.(type) {
					case DragPressView:
						s.dragging = v.DragPress(w, hit.id, hit.command, s.point, true) && s.pressed == hit
					case DragView:
						s.dragging = v.Drag(hit.id, hit.command, s.point, true) && s.pressed == hit
					}
					if s.dragging {
						s.dragCursor = s.cursorAt(s.point)
					}
					if s.dragging && win32.Active() == w.hwnd {
						w.focusTarget()
					}
				}
			} else {
				pressed := s.pressed
				double := s.double
				dragging := s.dragging
				w.cancelPress()
				if dragging {
					switch v := w.view.(type) {
					case DragPressView:
						v.DragPress(w, pressed.id, pressed.command, s.point, false)
					case DragView:
						v.Drag(pressed.id, pressed.command, s.point, false)
					}
				} else if pressed != (target{}) && pressed == hit {
					w.activateWith(hit, Activation{Point: s.point, Pointer: true, Double: double, Ctrl: wp&8 != 0, Shift: wp&4 != 0})
					if w.hwnd != 0 && hit.id != 0 && w.dialog == nil && win32.Active() == w.hwnd {
						w.focusTarget()
					}
				}
			}
		}
		if msg == wmMoveMouse && w.hoverMove(prevPoint, prevInside, wp) {
			return true
		}
	case wmKillFocus, wmCancel:
		w.CloseOverlay()
		w.cancelPress()
		s.inside = false
		if msg == wmKillFocus {
			s.focus = target{}
		}
		w.Invalidate()
		return false
	case wmCaptureChanged:
		s.dragging = false
		s.pressed = target{}
		w.CloseOverlay()
	case wmSysKeyDown:
		return w.systemShortcut(wp, lp)
	case wmKeyDown:
		if w.input.sessionSuspended {
			// Locked/disconnected session: swallow keyboard commands on window.
			return true
		}
		popup := w.overlay.view != nil
		win32.Update(w.hwnd)
		// Non-repeat registered shortcuts in active scope fire once and never also run KeyView.
		if w.handleShortcutKey(wp, lp) {
			return true
		}
		if popup {
			if w.overlay.view != nil {
				w.overlayKey(wp, lp)
			}
			return true
		}
		if wp == 27 {
			for _, child := range w.children {
				if child.composing {
					win32.Send(child.hwnd, wmKeyDown, wp, lp)
					return true
				}
			}
		}
		if v, ok := w.view.(KeyDownView); ok && w.dialog == nil && !w.choosingFile && v.KeyDown(w, uint32(wp)) {
			w.Invalidate()
			return true
		}
		switch wp {
		case 9:
			s.tab(win32.Shift())
			w.focusTarget()
		case 13, 32:
			if s.focus.id == 0 {
				return w.dispatchKeyView(wp, lp)
			}
			if lp&(1<<30) == 0 {
				w.activateWith(s.focus, Activation{Ctrl: win32.Control(), Shift: win32.Shift()})
			}
		case 'C':
			if w.copyShortcut(win32.Control(), lp&(1<<30) != 0) {
				return true
			}
			return w.dispatchKeyView(wp, lp)
		case 27:
			w.cancelPress()
			if w.dispatchKeyView(wp, lp) {
				return true
			}
			if w.modal() {
				w.requestUserClose()
			}
		default:
			if w.dispatchKeyView(wp, lp) {
				return true
			}
			switch wp {
			case 37:
				return w.MoveFocus(FocusLeft)
			case 38:
				return w.MoveFocus(FocusUp)
			case 39:
				return w.MoveFocus(FocusRight)
			case 40:
				return w.MoveFocus(FocusDown)
			}
			return false
		}
	}
	w.Invalidate()
	return true
}

const (
	hoverDamageFringe int32   = 2
	hoverMouseButtons uintptr = 0x0001 | 0x0002 | 0x0010 | 0x0020 | 0x0040
)

// hoverMove applies the opt-in HoverDamageView contract. It returns true when
// the move was handled as a partial or empty repaint (or a full repaint was
// already pending). Returning false asks the caller to issue a full
// invalidation, preserving conservative behavior for every unknown case.
func (w *Window) hoverMove(from gfx.Point, fromInside bool, wp uintptr) bool {
	s := &w.input
	if !fromInside || !s.inside || wp&hoverMouseButtons != 0 || s.dragging ||
		s.pressed != (target{}) || s.blocked || w.overlay.view != nil ||
		w.dialog != nil || w.modal() || w.choosingFile {
		return false
	}
	client := win32.Client(w.hwnd)
	if top := min(w.px(38), client.Bottom); from.Y < top || s.point.Y < top {
		return false
	}
	if !contains(client, from) || !contains(client, s.point) {
		return false
	}
	for _, c := range w.children {
		if c.visible && !c.parked && (contains(c.cut, from) || contains(c.cut, s.point)) {
			return false
		}
	}
	v, ok := w.view.(HoverDamageView)
	if !ok {
		return false
	}
	if w.paintFull {
		// A full invalidation is already pending and must not be narrowed.
		w.applyCursor()
		return true
	}
	r, partial := v.HoverDamage(from, s.point)
	if !partial {
		return false
	}
	r = intersect(r, client)
	if r.Right <= r.Left || r.Bottom <= r.Top {
		// true + empty means the view content did not change. Hits, focus and
		// cursor regions remain from the previous complete frame.
		w.applyCursor()
		return true
	}
	r.Left = max(client.Left, r.Left-hoverDamageFringe)
	r.Top = max(client.Top, r.Top-hoverDamageFringe)
	r.Right = min(client.Right, r.Right+hoverDamageFringe)
	r.Bottom = min(client.Bottom, r.Bottom+hoverDamageFringe)
	w.invalidateRect(r)
	w.applyCursor()
	return true
}

func (w *Window) copyShortcut(ctrl, repeat bool) bool {
	v, ok := w.view.(CopyView)
	t := w.input.focus
	if !ctrl || !ok || t.command == 0 || w.dialog != nil || w.choosingFile || w.overlay.view != nil {
		return false
	}
	if !repeat {
		v.Copy(w, t.id, t.command)
		w.Invalidate()
	}
	return true
}

func (w *Window) dispatchKeyView(wp, lp uintptr) bool {
	v, ok := w.view.(KeyView)
	if !ok || w.dialog != nil || w.choosingFile || w.overlay.view != nil {
		return false
	}
	if !v.Key(w, KeyEvent{
		Key: uint32(wp), Ctrl: win32.Control(), Shift: win32.Shift(), Alt: lp&(1<<29) != 0 || win32.Alt(),
		Repeat: lp&(1<<30) != 0,
	}) {
		return false
	}
	w.Invalidate()
	return true
}

// Preserve system menu and close behavior. Unhandled system keys must
// still reach the native window procedure.
func (w *Window) systemShortcut(key, flags uintptr) bool {
	switch key {
	case 0x12, 0x20, 0x73: // Alt, Space, F4
		return false
	}
	return w.input.sessionSuspended || w.handleShortcutKey(key, flags) || w.dispatchKeyView(key, flags)
}

// editDefersToKeyView selects the explicit shortcuts a native EDIT leaves
// unhandled. Ordinary characters, arrows and edit clipboard keys stay native.
func editDefersToKeyView(wp uintptr) bool {
	if win32.Alt() {
		return true
	}
	if win32.Control() {
		switch wp {
		case 'C', 'V', 'X', 'A', 'Z', 'Y', 0x23, 0x24, 0x25, 0x26, 0x27, 0x28:
			return false
		}
		return true
	}
	return wp >= 0x70 && wp <= 0x7b
}
