package host

import (
	"errors"
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

// WheelView receives wheel motion in Windows units (120 per notch) at a
// client coordinate. Keep fractional motion until a whole step is reached.
type WheelView interface {
	Wheel(point gfx.Point, delta int)
}

// NativeChild describes a persistent native control. Create must return a
// new, initially hidden WS_CHILD owned by parent. The host destroys it when
// no longer mounted. Layout runs on geometry, DPI or theme changes.
type NativeChild struct {
	Create func(parent uintptr) (uintptr, error)
	Layout func(hwnd uintptr, dpi int32, theme gfx.Theme)
}

// Edit is UI-thread state for a native Unicode edit. Use one stable instance
// per widget. Multiline edits wrap, scroll and commit CRLF line endings.
// Changing the mode remounts the control, preserving committed text only.
type Edit struct {
	Value       string
	Placeholder string
	Submit      CommandID // Enter outside IME composition. Zero disables submission.
	Cancel      CommandID // Optional Escape override outside IME composition.
	Tab         CommandID // Explicit Tab/Shift+Tab command outside IME composition; zero keeps native tab order.
	Navigate    bool      // Forward unmodified Up/Down to KeyView in a single-line search edit.
	Monospace   bool      // Use this window's code font, including after DPI changes.
	Multiline   bool      // Enter inserts a newline. Cannot combine with Password or Submit.
	ReadOnly    bool      // Text can still be selected.
	Password    bool      // Mask the display only. Value still contains plaintext.
	focus       bool
}

// RequestFocus moves focus to the edit on its next visible frame.
func (e *Edit) RequestFocus() { e.focus = true }

func (e *Edit) fontRole() gfx.FontRole {
	if e.Monospace {
		return gfx.FontMono
	}
	return gfx.FontBody
}

type childSlot struct {
	id                        WidgetID
	hwnd                      uintptr
	edit                      *Edit
	mode                      win32.EditMode
	native                    *NativeChild
	box, cut, hole            gfx.Rect
	dpi                       int32
	font                      uintptr
	last, placeholder         string
	mounted, visible, refresh bool
	writing, composing        bool
	parked                    bool
}

const (
	wmSetFont     = 0x30
	wmCommand     = 0x111
	wmColorEdit   = 0x133
	wmColorStatic = 0x138
	wmWheel       = 0x20a
	enChange      = 0x300
)

// FocusedEditID returns the native edit holding input focus in this window,
// including an offscreen edit. It returns zero for all other focus targets.
// Virtual lists can retain just this row even before the first focus repaint.
func (f *Frame) FocusedEditID() WidgetID {
	if f != nil && f.window != nil {
		if s := f.window.childByHandle(win32.Focus()); s != nil && s.edit != nil {
			return s.id
		}
	}
	return 0
}

func (f *Frame) reserve(id WidgetID) {
	if id == 0 {
		panic("winui: zero widget ID")
	}
	if _, ok := f.input.ids[id]; ok {
		panic("winui: duplicate widget ID")
	}
	f.input.ids[id] = struct{}{}
}

func intersect(a, b gfx.Rect) gfx.Rect {
	return gfx.Rect{Left: max(a.Left, b.Left), Top: max(a.Top, b.Top), Right: min(a.Right, b.Right), Bottom: min(a.Bottom, b.Bottom)}
}

func (w *Window) childByHandle(h uintptr) *childSlot {
	if h == 0 {
		return nil
	}
	for _, s := range w.children {
		if s.hwnd == h {
			return s
		}
	}
	return nil
}

// MountChild registers a native child in this frame. Box and viewport use
// physical client coordinates. Fully clipped children retain their state.
func (f *Frame) MountChild(id WidgetID, n *NativeChild, box, viewport gfx.Rect) (State, error) {
	if n == nil || n.Create == nil {
		return State{}, errors.New("winui: child factory missing")
	}
	return f.mount(id, nil, n, box, viewport)
}

// Edit mounts a native edit and participates in the frame's Tab order.
// The caller draws the surrounding shell with Theme.Search.
func (f *Frame) Edit(id WidgetID, e *Edit, box, viewport gfx.Rect) (State, error) {
	if e == nil {
		return State{}, errors.New("winui: missing edit state")
	}
	if e.Multiline && (e.Password || e.Submit != 0) {
		return State{}, errors.New("winui: multiline edits cannot mask text or submit on Enter")
	}
	return f.mount(id, e, nil, box, viewport)
}

func (f *Frame) mount(id WidgetID, e *Edit, n *NativeChild, box, viewport gfx.Rect) (State, error) {
	if f.window.overlay.view != nil && !f.input.blocked {
		return State{}, errors.New("winui: overlays support drawn controls only")
	}
	f.reserve(id)
	w := f.window
	if w.children == nil {
		w.children = make(map[WidgetID]*childSlot)
	}
	var mode win32.EditMode
	if e != nil {
		mode = win32.EditMode{Multiline: e.Multiline, Password: e.Password, ReadOnly: e.ReadOnly}
	}
	s := w.children[id]
	// A stable ID can move to a new slice address. Rebind a focused edit
	// with the same committed value without interrupting native composition.
	if s != nil && e != nil && s.edit != nil && e != s.edit && s.mode == mode && s.last == e.Value && win32.Focus() == s.hwnd {
		s.edit = e
	}
	if s != nil && (s.edit != e || s.native != n || s.mode != mode) {
		if e != nil && e == s.edit && win32.Focus() == s.hwnd {
			e.RequestFocus()
		}
		// Destruction may synchronously send focus/IME notifications.
		// Do not publish pre-edit text over the committed model on remount.
		s.writing = true
		win32.Destroy(s.hwnd)
		s = nil
	}
	if s == nil {
		create := mode.Create
		if n != nil {
			create = n.Create
		}
		h, err := create(w.hwnd)
		if err != nil {
			return State{}, err
		}
		if h == 0 || win32.Parent(h) != w.hwnd || w.childByHandle(h) != nil {
			return State{}, errors.New("winui: expected a new child of this window")
		}
		s = &childSlot{id: id, hwnd: h, edit: e, mode: mode, native: n, refresh: true}
		if !win32.Bind(h, childProc, 1, w.token) {
			win32.Destroy(h)
			return State{}, errors.New("winui: could not subclass child")
		}
		w.children[id] = s
	}
	s.mounted = true
	cut := intersect(intersect(box, viewport), f.clipRect())
	if e != nil {
		if font := f.Fonts.Font(e.fontRole()).Primary; font != s.font {
			win32.Send(s.hwnd, wmSetFont, font, 0)
			s.font = font
			s.refresh = true
		}
		if e.Placeholder != s.placeholder {
			s.placeholder = e.Placeholder
			s.refresh = true
		}
		if !s.composing && s.last != e.Value {
			s.writing = true
			text := e.Value
			if mode.Multiline {
				text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
			}
			ok := win32.SetText(s.hwnd, text)
			s.writing = false
			if !ok {
				s.hide(w)
				return State{}, errors.New("winui: failed to set edit text")
			}
			s.last = text
			e.Value = text
			s.refresh = true
		}
	}
	if cut.Right <= cut.Left || cut.Bottom <= cut.Top {
		if e != nil && s.visible && win32.Focus() == s.hwnd {
			if !s.parked {
				// Subtract the entire cut, retaining focus but no pixels.
				if !win32.ClipChild(s.hwnd, s.box, s.cut, s.cut) {
					s.hide(w)
					return State{}, nil
				}
				s.parked = true
				w.Invalidate()
			}
			return State{}, nil
		}
		s.parked = false
		s.hide(w)
		return State{}, nil
	}
	wasParked := s.parked
	if s.parked || !s.visible || s.box != box || s.cut != cut || s.dpi != f.DPI {
		s.parked = false
		wasVisible := s.visible
		if !win32.PositionChild(s.hwnd, box, cut) {
			s.hide(w)
			return State{}, errors.New("winui: child positioning failed")
		}
		s.box, s.cut, s.dpi = box, cut, f.DPI
		s.hole = gfx.Rect{}
		// BeginPaint may already have excluded the old window region.
		if wasVisible {
			w.Invalidate()
		}
		s.refresh = true
	}
	if s.refresh && n != nil && n.Layout != nil {
		n.Layout(s.hwnd, f.DPI, f.Theme)
	}
	if !s.visible {
		s.visible = true
		win32.Show(s.hwnd, 4) // SW_SHOWNOACTIVATE
	}
	if e != nil && wasParked && win32.Focus() == s.hwnd && !w.input.blocked {
		w.input.focus = target{id: id}
	}
	return w.input.add(target{id: id}, cut), nil
}

func (s *childSlot) hide(w *Window) {
	if !s.visible {
		return
	}
	if win32.Focus() == s.hwnd {
		win32.SetFocus(w.hwnd)
	}
	s.visible = false
	win32.Show(s.hwnd, 0)
	w.Invalidate()
}

// DestroyWindow transfers focus synchronously, including to owned windows.
// Freeze pending pre-edit before any of those notifications can publish it.
func (w *Window) prepareDestroy() {
	for _, s := range w.children {
		if s.composing {
			s.writing = true
		}
	}
	if w.dialog != nil {
		w.dialog.prepareDestroy()
	}
}

func (w *Window) finishChildren() {
	cover := w.overlay.bounds
	if w.overlay.view == nil {
		cover = w.frame.notice
	}
	for _, s := range w.children {
		if !s.mounted {
			// Destruction notifies focus/IME synchronously; never publish the
			// transient pre-edit text over the committed model while unmounting.
			s.writing = true
			s.hide(w)
			win32.Destroy(s.hwnd)
		}
	}
	// A replacement may request focus in this frame. Destroy stale children
	// first so map iteration order cannot trigger an early focus-loss publish.
	for _, s := range w.children {
		if !s.mounted || !s.visible || s.parked {
			continue
		}
		hole := intersect(s.cut, cover)
		if hole.Left >= hole.Right || hole.Top >= hole.Bottom {
			hole = gfx.Rect{}
		}
		if hole != s.hole {
			if !win32.ClipChild(s.hwnd, s.box, s.cut, hole) {
				s.hide(w)
				w.CloseOverlay()
				continue
			}
			s.hole, s.refresh = hole, true
			// BeginPaint may still exclude pixels covered by the old region.
			w.Invalidate()
		}
		if s.refresh {
			s.refresh = false
			win32.Refresh(s.hwnd)
		}
		if s.edit != nil && s.edit.focus && w.dialog == nil && w.overlay.view == nil && win32.Active() == w.hwnd {
			s.edit.focus = false
			win32.SetFocus(s.hwnd)
		}
	}
}

func (w *Window) focusTarget() {
	if s := w.children[w.input.focus.id]; s != nil && s.visible && !s.parked {
		win32.SetFocus(s.hwnd)
	} else {
		win32.SetFocus(w.hwnd)
	}
}

// The native EDIT owns IME results and UTF-16 decoding. Never replay
// WM_IME_CHAR / WM_CHAR or filter on transient pre-edit text.
func (s *childSlot) publish(w *Window) {
	if s.writing || s.composing {
		return
	}
	value := win32.ControlText(s.hwnd)
	if value != s.last {
		toggleCue := value == "" || s.last == ""
		s.last = value
		s.edit.Value = value
		if toggleCue && s.placeholder != "" {
			s.refresh = true
		}
		w.Invalidate()
	}
}

var childProc uintptr

func init() { childProc = windows.NewCallback(dispatchChild) }

func dispatchChild(h, msg, wp, lp, subclass, token uintptr) uintptr {
	value, ok := routes.Load(token)
	if !ok {
		return win32.ChildDefault(h, msg, wp, lp)
	}
	w := value.(*Window)
	s := w.childByHandle(h)
	if s == nil {
		return win32.ChildDefault(h, msg, wp, lp)
	}
	switch msg {
	case wmNCDestroy:
		delete(w.children, s.id)
		win32.Unbind(h, childProc, subclass)
		return win32.ChildDefault(h, msg, wp, lp)
	case 7: // WM_SETFOCUS
		w.input.focus = target{id: s.id}
		w.Invalidate()
	case wmKillFocus:
		if w.input.focus.id == s.id {
			w.input.focus = target{}
		}
		w.Invalidate()
	}
	if s.edit == nil {
		return win32.ChildDefault(h, msg, wp, lp)
	}
	if w.input.sessionSuspended {
		switch msg {
		case wmKeyDown, wmSysKeyDown, 0x102, 0x106, 0x10d, 0x10f, 0x286:
			return 0
		}
	}
	switch msg {
	case 0x10d: // WM_IME_STARTCOMPOSITION
		s.composing = true
		if s.placeholder != "" && s.last == "" {
			win32.Refresh(h)
		}
	case 0x10f: // Only pre-edit data opens a composition. Some IMEs
		// deliver a standalone result without an end notification.
		if lp&8 != 0 {
			s.composing = true
		} // GCS_COMPSTR
	case wmSysKeyDown:
		if !s.composing && !win32.Control() && w.systemShortcut(wp, lp) {
			return 0
		}
	case wmKeyDown:
		switch wp {
		case 9:
			if s.composing {
				return win32.ChildDefault(h, msg, wp, lp)
			}
			if w.dialog != nil || w.choosingFile || w.overlay.view != nil || s.parked || !s.visible {
				return 0
			}
			if cmd := s.edit.Tab; cmd != 0 {
				s.publish(w)
				w.activateWith(target{id: s.id, command: cmd}, Activation{Ctrl: win32.Control(), Shift: win32.Shift()})
				return 0
			}
			w.input.focus = target{id: s.id}
			w.input.tab(win32.Shift())
			w.focusTarget()
			w.Invalidate()
			return 0
		case 27:
			if s.composing {
				// Cancellation can synchronously send END/EN_CHANGE. Keep both
				// the model and the native EDIT at the last committed value.
				s.writing = true
				win32.CancelIME(h)
				s.composing = false
				if win32.ControlText(h) != s.last {
					win32.SetText(h, s.last)
				}
				s.writing = false
				win32.Refresh(h)
			} else if cmd := s.edit.Cancel; cmd != 0 {
				if w.dialog == nil && !w.choosingFile && w.overlay.view == nil {
					w.activate(target{id: s.id, command: cmd})
				}
			} else if w.modal() {
				w.requestUserClose()
			} else if !s.mode.ReadOnly && !s.mode.Multiline {
				win32.SetText(h, "")
			}
			return 0
		case 13:
			if s.composing || s.mode.Multiline {
				return win32.ChildDefault(h, msg, wp, lp)
			}
			s.publish(w)
			if cmd := s.edit.Submit; cmd != 0 && w.dialog == nil && !w.choosingFile && w.overlay.view == nil {
				w.activate(target{id: s.id, command: cmd})
			}
			return 0
		}
		navigate := s.edit.Navigate && !s.mode.Multiline && (wp == 38 || wp == 40) &&
			!win32.Shift() && !win32.Control() && !win32.Alt()
		if !s.composing && (navigate || editDefersToKeyView(wp)) && (w.handleShortcutKey(wp, lp) || w.dispatchKeyView(wp, lp)) {
			return 0
		}
	case 0x102: // WM_CHAR
		if wp == 9 || wp == 27 || (wp == 13 && (!s.mode.Multiline || s.composing)) {
			return 0
		}
	}
	ret := win32.ChildDefault(h, msg, wp, lp)
	switch msg {
	case 0x000c: // WM_SETTEXT does not always send EN_CHANGE for multiline EDIT.
		if ret != 0 && s.mode.Multiline {
			s.publish(w)
		}
	case 0x10e, wmKillFocus: // WM_IME_ENDCOMPOSITION, or native focus transfer
		s.composing = false
		s.publish(w)
		win32.Refresh(h)
	case wmPaint, 0x318: // WM_PRINTCLIENT
		if !s.composing && s.placeholder != "" && s.last == "" && win32.ControlText(h) == "" && s.font != 0 {
			dc := wp
			if msg == wmPaint {
				dc = win32.GetDC(h)
			}
			if dc != 0 {
				r := win32.Client(h)
				r.Left += w.px(2)
				font := gfx.Font{Primary: s.font}
				if w.fonts != nil {
					font = w.fonts.Font(s.edit.fontRole())
				}
				if s.mode.Multiline {
					r.Top += w.px(2)
					r.Right -= w.px(2)
					font.DrawWrapped(dc, r, w.options.Theme.Muted, s.placeholder)
				} else {
					font.DrawText(dc, r, w.options.Theme.Muted, s.placeholder, gfx.AlignLeft)
				}
				if msg == wmPaint {
					win32.ReleaseDC(h, dc)
				}
			}
		}
	}
	return ret
}
