package host

import (
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

// One class procedure for the process. A token remains live only between
// Open and WM_NCDESTROY. No window, DPI or painter is selected globally.
var (
	register = sync.OnceValue(func() error {
		win32.EnableDPI()
		return win32.Register(dispatch)
	})
	nextToken atomic.Uintptr
	routes    sync.Map // uintptr -> *Window
)

// App owns one message loop. Use only on the Run thread.
type App struct {
	thread  uint32
	windows map[*Window]struct{}
	exiting bool
}

// Backdrop selects an optional whole-window system background material.
// BackdropNone is the zero value and keeps the original solid rendering path.
type Backdrop = win32.Backdrop

const (
	BackdropNone    = win32.BackdropNone
	BackdropMica    = win32.BackdropMica
	BackdropAcrylic = win32.BackdropAcrylic
	// BackdropBlur is reported only when Mica falls back to ordinary blur.
	BackdropBlur = win32.BackdropBlur
)

// Options dimensions are logical pixels at 96 DPI.
type Options struct {
	Title               string
	Width, Height       int32
	MinWidth, MinHeight int32
	Theme               gfx.Theme
	// Opacity is the whole-window alpha. Both the Go zero value 0 and 255
	// mean fully opaque, so an omitted field never hides a window. Values
	// 1..254 are translucent; interactive UI should generally stay at or above 128.
	Opacity uint8
	// Backdrop selects an optional system backdrop. Zero is BackdropNone.
	Backdrop Backdrop
	// BackdropTint blends the theme page color into an active system
	// backdrop, including the caption. Zero leaves native materials
	// untouched and uses a theme-dependent tint on fallback blur.
	BackdropTint uint8
	// TopMost places the window in the always-on-top band at open.
	TopMost bool
	// IconICO supplies optional .ico bytes for the large and small window icons.
	IconICO []byte
	// Placement optionally supplies a physical screen rectangle and restore
	// state. It is clamped to the nearest connected monitor work area.
	Placement *Placement
}

// View is called on the UI thread. Draw only records a frame. Change window
// state from Activate or Post, never while drawing.
type View interface {
	Draw(*Frame)
	Activate(*Window, WidgetID, CommandID)
}

// Native frame margins belong to either the backdrop or the shadow.
// Keep dispatch and the last successful shadow state local to each HWND.
type windowEffects struct {
	setBackdrop                          func(uintptr, Backdrop, bool) Backdrop
	setShadow                            func(uintptr, bool) bool
	shadowKnown, shadowEnabled, updating bool
}

// Window owns all drawing and interaction state. Only Done and Post may be
// called from background goroutines. A closed Window cannot be reopened.
type Window struct {
	app               *App
	token, hwnd       uintptr
	options           Options
	view              View
	dpi               int32
	opacity           uint8
	backdrop          Backdrop
	effectiveBackdrop Backdrop
	effects           windowEffects
	active            bool

	frame                    Frame
	buffer                   *gfx.Surface
	fonts                    *gfx.FontSet
	raster                   gfx.Raster
	icons                    gfx.IconCache
	input                    inputState
	overlay                  overlayState
	wake                     time.Time
	reclaimAt                time.Time
	reclaimGen               uint64
	idleReclaimed            bool
	lastClient               gfx.Rect
	drawing                  bool
	paintFull                bool
	paintClip                gfx.Rect
	paintClipped             bool
	stats                    paintStats
	children                 map[WidgetID]*childSlot
	editBrush                uintptr
	iconLarge                uintptr
	iconSmall                uintptr
	owner, dialog            *Window
	choosingFile             bool
	closeAfterFile           bool
	clip                     textClipboard
	clipPending              bool
	restoreFocus             target
	trays                    []*Tray
	traySeq                  uint32
	externalOwner, prevFocus uintptr
	onClose                  func()
	a11y                     *a11yWindowState

	mu              sync.Mutex
	queue           []func()
	placementQueued bool
	done            chan struct{}
}

// Run pins the current goroutine and pumps until the last window closes.
// Returning an error from start also tears down any windows already opened.
func Run(start func(*App) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := register(); err != nil {
		return err
	}
	a := &App{thread: windows.GetCurrentThreadId(), windows: make(map[*Window]struct{})}
	defer func() {
		a.exiting = true
		for w := range a.windows {
			w.prepareDestroy()
		}
		for w := range a.windows {
			win32.Destroy(w.hwnd)
		}
	}()
	if err := start(a); err != nil {
		return err
	}
	for len(a.windows) > 0 {
		if more, err := win32.Pump(); !more {
			return err
		}
	}
	return nil
}

func (a *App) Open(o Options, v View) (*Window, error) {
	return a.open(o, v, nil, 0, nil)
}

// OpenModal shows a fixed-size dialog on this loop. Only its owner is
// disabled. Closing the dialog restores the owner's previous focus.
func (w *Window) OpenModal(o Options, v View) (*Window, error) {
	if w.hwnd == 0 || w.dialog != nil || w.choosingFile {
		return nil, errors.New("winui: modal owner unavailable")
	}
	if o.Theme == (gfx.Theme{}) {
		o.Theme = w.options.Theme
	}
	w.CloseOverlay()
	return w.app.open(o, v, w, 0, nil)
}

// OpenOwnedModal opens a fixed-size modal for an external HWND on its
// existing UI thread. The caller keeps pumping messages. Only ownerHWND is
// disabled. onClose runs once on the UI thread after resources are released.
func OpenOwnedModal(ownerHWND uintptr, o Options, v View, onClose func()) (*Window, error) {
	if ownerHWND == 0 || v == nil || !win32.Enabled(ownerHWND) || win32.WindowThread(ownerHWND) != windows.GetCurrentThreadId() {
		return nil, errors.New("winui: expected an enabled owner on the current UI thread and a view")
	}
	if err := register(); err != nil {
		return nil, err
	}
	a := &App{thread: windows.GetCurrentThreadId(), windows: make(map[*Window]struct{})}
	return a.open(o, v, nil, ownerHWND, onClose)
}

func (w *Window) modal() bool { return w.owner != nil || w.externalOwner != 0 }

func (a *App) open(o Options, v View, owner *Window, external uintptr, onClose func()) (*Window, error) {
	if a.thread != windows.GetCurrentThreadId() || a.exiting || v == nil {
		return nil, errors.New("winui: Open requires a live UI thread and view")
	}
	o.MinWidth = max(240, o.MinWidth)
	o.MinHeight = max(96, o.MinHeight)
	if o.Width <= 0 {
		o.Width = 800
	}
	if o.Height <= 0 {
		o.Height = 540
	}
	if o.Theme == (gfx.Theme{}) {
		o.Theme = gfx.DefaultTheme(false)
	}
	if o.Placement != nil {
		p := *o.Placement
		if p.Width <= 0 {
			p.Width = o.Width
		}
		if p.Height <= 0 {
			p.Height = o.Height
		}
		o.Placement = &p
	}
	token := nextToken.Add(1)
	parent := external
	if owner != nil {
		parent = owner.hwnd
	}
	w := &Window{app: a, options: o, view: v, token: token, dpi: win32.DPI(parent), opacity: 255, owner: owner, externalOwner: external, done: make(chan struct{}), paintFull: true}
	w.effects = windowEffects{setBackdrop: win32.ApplyBackdrop, setShadow: win32.ApplyWindowShadow}
	if owner != nil {
		w.dpi = owner.dpi
	}
	routes.Store(token, w)
	h, err := win32.Create(o.Title, token, w.initialBounds(), parent)
	if err != nil {
		routes.Delete(token)
		return nil, err
	}
	if dpi := win32.DPI(h); external == 0 && dpi != w.dpi {
		w.changeDPI(dpi)
		win32.Place(h, w.initialBounds())
	}
	if o.Opacity != 0 && o.Opacity != 255 && win32.SetWindowOpacity(h, o.Opacity) {
		w.opacity = o.Opacity
	}
	if o.Backdrop != BackdropNone {
		w.SetBackdrop(o.Backdrop)
	}
	if len(o.IconICO) > 0 {
		if err := w.SetIconICO(o.IconICO); err != nil {
			win32.Destroy(h)
			return nil, err
		}
	}
	if o.TopMost {
		w.SetTopMost(true)
	}
	if _, ok := v.(DropView); ok {
		win32.AcceptFiles(h, true)
	}
	if owner != nil {
		owner.dialog = w
		w.restoreFocus = owner.input.focus
		if child := owner.childByHandle(win32.Focus()); child != nil {
			w.restoreFocus = target{id: child.id}
		}
		win32.Enable(parent, false)
	} else if external != 0 {
		w.prevFocus = win32.Focus()
		w.onClose = onClose
		win32.Enable(parent, false)
	}
	show := uintptr(1)
	if o.Placement != nil && o.Placement.Maximized {
		show = 3 // SW_SHOWMAXIMIZED
	}
	w.input.sessionRegistered = win32.WatchSession(h)
	w.syncWindowShadow()
	win32.Show(h, show)
	win32.Update(h)
	return w, nil
}

func (w *Window) initialBounds() gfx.Rect {
	if w.options.Placement != nil {
		p := clampPlacement(*w.options.Placement)
		return gfx.Rect{Left: p.Left, Top: p.Top, Right: p.Left + p.Width, Bottom: p.Top + p.Height}
	}
	anchor := w.hwnd
	if w.owner != nil {
		anchor = w.owner.hwnd
	} else if w.externalOwner != 0 {
		anchor = w.externalOwner
	}
	_, work := win32.WorkArea(anchor)
	o := w.options
	x, y := work.Right-work.Left, work.Bottom-work.Top
	width, height := min(x, w.px(max(o.MinWidth, o.Width))), min(y, w.px(max(o.MinHeight, o.Height)))
	offset := w.px(int32(len(w.app.windows)%6) * 22)
	left := work.Left + min(x-width, (x-width)/2+offset)
	top := work.Top + min(y-height, (y-height)/2+offset)
	if w.modal() {
		b := win32.Bounds(anchor)
		left = max(work.Left, min(work.Right-width, b.Left+(b.Right-b.Left-width)/2))
		top = max(work.Top, min(work.Bottom-height, b.Top+(b.Bottom-b.Top-height)/2))
	}
	return gfx.Rect{Left: left, Top: top, Right: left + width, Bottom: top + height}
}
func (w *Window) px(n int32) int32      { return scale(n, w.dpi) }
func (w *Window) DPI() int32            { return w.dpi }
func (w *Window) Done() <-chan struct{} { return w.done }

// Opacity returns the effective whole-window alpha, always 1..255. A window
// opened without an alpha or after SetOpacity(0/255) reports 255.
func (w *Window) Opacity() uint8 {
	if w == nil || w.opacity == 0 {
		return 255
	}
	return w.opacity
}

// SetOpacity changes the whole-window alpha on the UI thread. Alpha 0 is
// treated as 255 (fully opaque). It returns false after the window closes or
// when the native layered-window attribute cannot be applied.
func (w *Window) SetOpacity(alpha uint8) bool {
	if w == nil || w.hwnd == 0 || (w.app != nil && w.app.thread != windows.GetCurrentThreadId()) {
		return false
	}
	effective := alpha
	if effective == 0 {
		effective = 255
	}
	if !win32.SetWindowOpacity(w.hwnd, effective) {
		return false
	}
	w.opacity = effective
	w.options.Opacity = effective
	return true
}

// Backdrop returns the backdrop requested for this window.
func (w *Window) Backdrop() Backdrop {
	if w == nil {
		return BackdropNone
	}
	return w.backdrop
}

// EffectiveBackdrop reports the applied material, including BackdropBlur
// for a legacy Mica fallback and BackdropNone for a solid window.
func (w *Window) EffectiveBackdrop() Backdrop {
	if w == nil {
		return BackdropNone
	}
	return w.effectiveBackdrop
}

func (w *Window) applyBackdrop() Backdrop {
	if w == nil || w.hwnd == 0 {
		if w != nil {
			w.effectiveBackdrop = BackdropNone
		}
		return BackdropNone
	}
	// Applying or removing a material may change margins even on failure.
	// Ignore nested size notifications until the actual material is known.
	e := &w.effects
	e.shadowKnown = false
	e.updating = true
	w.effectiveBackdrop = e.setBackdrop(w.hwnd, w.backdrop, w.options.Theme.IsDark())
	e.updating = false
	w.syncWindowShadow()
	return w.effectiveBackdrop
}

// SetBackdrop requests a system backdrop on the UI thread and returns the
// material actually in effect. Unsupported environments silently return
// BackdropNone; the requested value remains observable through Backdrop().
func (w *Window) SetBackdrop(kind Backdrop) Backdrop {
	if w == nil {
		return BackdropNone
	}
	if kind != BackdropMica && kind != BackdropAcrylic {
		kind = BackdropNone
	}
	w.backdrop = kind
	got := w.applyBackdrop()
	if w.hwnd != 0 {
		w.Invalidate()
	}
	return got
}

// syncWindowShadow keeps the non-maximized main window's 1px DWM frame (and
// native shadow) active only while solid chrome is drawn. Glass backdrops own
// {-1,-1,-1,-1} margins and their own system shadow; modals use their class.
func (w *Window) syncWindowShadow() {
	if w == nil || w.hwnd == 0 || w.modal() || w.effectiveBackdrop != BackdropNone || w.effects.updating {
		return
	}
	e := &w.effects
	enabled := !win32.Zoomed(w.hwnd)
	if e.shadowKnown && e.shadowEnabled == enabled {
		return
	}
	e.updating = true
	e.shadowKnown = e.setShadow(w.hwnd, enabled)
	e.shadowEnabled = enabled
	e.updating = false
}

// BackdropTint returns the configured alpha, resolving zero on ordinary
// fallback blur only. Do not overwrite the preference: Mica may recover.
func (w *Window) BackdropTint() uint8 {
	if w == nil {
		return 0
	}
	if w.effectiveBackdrop == BackdropBlur && w.options.BackdropTint == 0 {
		if w.options.Theme.IsDark() {
			return 168
		}
		return 112
	}
	return w.options.BackdropTint
}

// SetBackdropTint updates the backdrop tint on the UI thread and repaints
// when a system backdrop is active. Zero restores the material default.
func (w *Window) SetBackdropTint(alpha uint8) {
	if w == nil || (w.app != nil && w.app.thread != windows.GetCurrentThreadId()) || w.hwnd == 0 {
		return
	}
	if w.options.BackdropTint == alpha {
		return
	}
	before := w.BackdropTint()
	w.options.BackdropTint = alpha
	if w.effectiveBackdrop != BackdropNone && before != w.BackdropTint() {
		w.Invalidate()
	}
}

// SetTitle keeps the native caption (task switcher) and painted title in sync.
func (w *Window) SetTitle(title string) bool {
	if w.hwnd == 0 || !win32.SetText(w.hwnd, title) {
		return false
	}
	w.options.Title = title
	w.Invalidate()
	return true
}

func (w *Window) SetTheme(t gfx.Theme) {
	if w.options.Theme == t {
		return
	}
	w.options.Theme = t
	win32.ReleaseBrush(w.editBrush)
	w.editBrush = 0
	for _, s := range w.children {
		s.refresh = true
	}
	w.icons.Close()
	if w.backdrop != BackdropNone {
		w.applyBackdrop()
	}
	w.Invalidate()
}
func (w *Window) Invalidate() {
	if w.hwnd != 0 {
		w.paintFull = true
		win32.Invalidate(w.hwnd)
	}
}

// invalidateRect requests a partial repaint. A pending full invalidation is
// never downgraded by a later partial request.
func (w *Window) invalidateRect(r gfx.Rect) {
	if w.hwnd == 0 || w.paintFull {
		return
	}
	b := win32.Client(w.hwnd)
	r = intersect(r, b)
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	win32.InvalidateRect(w.hwnd, r)
}

// Close requests shutdown. External modals close synchronously on their
// owner's thread so native callers can replace them without a nested pump.
// A native file dialog delays shutdown until it returns.
func (w *Window) Close() {
	if w.hwnd != 0 && w.externalOwner != 0 {
		win32.Send(w.hwnd, wmRequestClose, w.token, 0)
		return
	}
	if w.hwnd != 0 {
		win32.Post(w.hwnd, wmRequestClose, w.token)
	}
}

// Post schedules work without waiting for the UI thread. A full queue or
// closed window returns false. Unprocessed callbacks expire on destruction.
func (w *Window) Post(fn func()) bool {
	if fn == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.hwnd == 0 || len(w.queue) >= 64 {
		return false
	}
	if len(w.queue) == 0 && !win32.Post(w.hwnd, wmTasks, w.token) {
		return false
	}
	w.queue = append(w.queue, fn)
	return true
}

func (w *Window) drain() {
	w.mu.Lock()
	batch := w.queue
	w.queue = nil
	w.mu.Unlock()
	for _, fn := range batch {
		if w.hwnd == 0 {
			return
		}
		fn()
	}
}

func (w *Window) closeGraphics() {
	w.paintFull = true
	w.buffer.Close()
	w.buffer = nil
	if w.fonts != nil {
		w.fonts.Close()
		w.fonts = nil
	}
	w.icons.Close()
	w.raster.Close()
	w.frame = Frame{}
}

func (w *Window) detach() {
	w.destroyAccessibility() // invalidate and release root provider before teardown
	win32.StopReclaim(w.hwnd)
	w.reclaimAt = time.Time{}
	w.reclaimGen = 0
	w.idleReclaimed = false
	if !w.wake.IsZero() {
		win32.StopWake(w.hwnd)
		w.wake = time.Time{}
	}
	w.clip = nil
	w.clipPending = false
	if trays := w.trays; len(trays) != 0 {
		w.trays = nil
		for _, t := range trays {
			if t != nil {
				t.Close()
			}
		}
	}
	win32.ReleaseBrush(w.editBrush)
	w.editBrush = 0
	if w.iconLarge != 0 {
		win32.DestroyIcon(w.iconLarge)
		w.iconLarge = 0
	}
	if w.iconSmall != 0 {
		win32.DestroyIcon(w.iconSmall)
		w.iconSmall = 0
	}
	w.children = nil
	if o := w.owner; o != nil && o.dialog == w {
		o.dialog = nil
		if !w.app.exiting && o.hwnd != 0 {
			win32.Enable(o.hwnd, true)
			o.input.focus = w.restoreFocus
			if active := win32.Active(); active == w.hwnd || active == 0 || active == o.hwnd {
				win32.Activate(o.hwnd)
				o.focusTarget()
			}
			o.Invalidate()
		}
		w.owner = nil
	}
	if h := w.externalOwner; h != 0 && win32.WindowThread(h) == w.app.thread {
		win32.Enable(h, true)
		// Never move focus away from another application or unrelated window.
		fg, active := win32.Foreground(), win32.Active()
		if (fg == w.hwnd || fg == 0 || fg == h) && (active == w.hwnd || active == 0 || active == h) {
			win32.Activate(h)
			focus := w.prevFocus
			if !win32.Descendant(h, focus) || !win32.Enabled(focus) {
				focus = h
			}
			win32.SetFocus(focus)
		}
	}
	routes.Delete(w.token)
	delete(w.app.windows, w)
	w.mu.Lock()
	w.hwnd = 0
	w.queue = nil
	close(w.done)
	w.mu.Unlock()
	w.input = inputState{}
	w.overlay = overlayState{}
	w.view = nil
	w.closeGraphics()
	w.externalOwner, w.prevFocus = 0, 0
	if closed := w.onClose; closed != nil {
		w.onClose = nil
		closed()
	}
}

func (w *Window) changeDPI(n int32) {
	if n <= 0 || n == w.dpi {
		return
	}
	w.dpi = n
	for _, s := range w.children {
		if s.edit != nil {
			win32.Send(s.hwnd, wmSetFont, 0, 0)
			s.font = 0
		}
	}
	w.closeGraphics()
	w.resetLayout()
}

const (
	wmSize                  = 5
	wmKillFocus             = 8
	wmPaint                 = 15
	wmClose                 = 16
	wmErase                 = 20
	wmCancel                = 31
	wmMinMax                = 36
	wmNCCreate              = 0x81
	wmNCDestroy             = 0x82
	wmNCCalc                = 0x83
	wmNCHit                 = 0x84
	wmCaptionDouble         = 0xa3
	wmKeyDown               = 0x100
	wmSysKeyDown            = 0x104
	wmMoveMouse             = 0x200
	wmDown                  = 0x201
	wmUp                    = 0x202
	wmDouble                = 0x203
	wmCaptureChanged        = 0x215
	wmLeave                 = 0x2a3
	wmShowWindow            = 0x18
	wmDPI                   = 0x2e0
	wmDwmCompositionChanged = 0x31e
	wmSetCursor             = 0x20
	wmDropFiles             = 0x233
	wmTray                  = 0x8003
	wmTasks                 = 0x8001
	wmRequestClose          = 0x8002
)

func dispatch(hwnd, msg, wp, lp uintptr) uintptr {
	var token uintptr
	if msg == wmNCCreate {
		// CREATESTRUCTW.lpCreateParams is the first field.
		token = *win32.MessageData[uintptr](lp)
	} else {
		token = win32.Token(hwnd)
	}
	val, ok := routes.Load(token)
	if !ok {
		return win32.Default(hwnd, msg, wp, lp)
	}
	w := val.(*Window)
	if msg == wmNCCreate {
		win32.SetToken(hwnd, token)
		if win32.Token(hwnd) != token {
			return 0
		}
		w.hwnd = hwnd
		w.app.windows[w] = struct{}{}
		return 1
	}
	if w.hwnd != hwnd {
		return win32.Default(hwnd, msg, wp, lp)
	}
	if msg != 0 && msg == uintptr(win32.TaskbarCreatedMessage()) {
		w.readdTrays()
		return 0
	}
	switch msg {
	case 0x7e, 0x1a: // WM_DISPLAYCHANGE, WM_SETTINGCHANGE (SPI_SETWORKAREA).
		// Let Windows migrate windows first. Coalesce the burst per HWND,
		// then recheck live bounds and visibility without activating it.
		if msg == 0x1a && w.input.hc.track {
			w.RefreshHighContrast()
		}
		if (msg == 0x7e || wp == 0x2f) && !w.placementQueued && !w.modal() && win32.IsWindowVisible(hwnd) {
			w.placementQueued = w.Post(func() {
				w.placementQueued = false
				w.RecheckPlacement(0, 0)
			})
		}
	case 0x15, 0x31a: // WM_SYSCOLORCHANGE, WM_THEMECHANGED: refresh opt-in high contrast only.
		if w.input.hc.track {
			w.RefreshHighContrast()
		}
	case 0x2b1: // WM_WTSSESSION_CHANGE (session lock/unlock or RDP connect/disconnect codes).
		w.handleSessionEventCode(uint32(wp))
		return 0
	case 3, 10: // WM_MOVE, WM_ENABLE: screen geometry and modal state can change without a paint.
		if w.a11y != nil {
			w.Invalidate()
		}
	case wmGetObject:
		if ret, handled := w.handleA11yGetObject(hwnd, wp, lp); handled {
			return ret
		}
	case 0x113: // WM_TIMER
		if wp == win32.WakeID {
			win32.StopWake(hwnd)
			w.wake = time.Time{}
			w.Invalidate()
			return 0
		}
		if wp == win32.ReclaimID {
			w.handleReclaimTimer()
			return 0
		}
	case wmShowWindow:
		// WM_SHOWWINDOW precedes visibility changes. Always let Windows
		// process owner-driven show/hide before checking the actual state.
		result := win32.Default(hwnd, msg, wp, lp)
		if wp == 0 || win32.IsIconic(hwnd) {
			w.invalidateAccessibility()
			w.armIdleReclaim()
		} else {
			w.cancelIdleReclaim()
			w.Invalidate()
		}
		return result
	case 0x7b: // WM_CONTEXTMENU
		if wp == hwnd && w.contextMenu(lp) {
			return 0
		}
	case 6: // WM_ACTIVATE
		if wp&0xffff == 0 {
			w.CloseOverlay()
		}
		active := wp&0xffff != 0
		if w.active != active {
			w.active = active
			w.Invalidate()
		}
	case 0x204, 0x207: // WM_RBUTTONDOWN, WM_MBUTTONDOWN
		if w.overlay.view != nil {
			w.CloseOverlay()
			return 0
		}
	case wmClose:
		// User-initiated close: CloseView may veto it. Window.Close() remains
		// the programmatic path and posts wmRequestClose directly.
		w.requestUserClose()
		return 0
	case wmRequestClose:
		if wp == w.token {
			if w.choosingFile {
				w.closeAfterFile = true
				return 0
			}
			w.prepareDestroy()
			if dialog := w.dialog; dialog != nil {
				// Owner shutdown must not reactivate the window being closed.
				dialog.owner = nil
				w.dialog = nil
			}
			if w.owner != nil && w.owner.hwnd != 0 {
				win32.Enable(w.owner.hwnd, true)
			}
			if w.externalOwner != 0 {
				// Allow Windows to reactivate the owner during DestroyWindow.
				win32.Enable(w.externalOwner, true)
			}
			win32.Destroy(hwnd)
		}
		return 0
	case wmCaptionDouble:
		if wp == 2 && !w.modal() {
			w.activate(target{caption: maxButton})
			return 0
		}
	case 2: // WM_DESTROY, before the HWND loses its token.
		if w.input.sessionRegistered {
			w.input.sessionRegistered = false
			win32.UnwatchSession(hwnd)
		}
	case wmNCDestroy:
		win32.SetToken(hwnd, 0)
		w.detach()
	case wmCommand:
		if wp>>16 == enChange {
			if s := w.childByHandle(lp); s != nil && s.edit != nil {
				s.publish(w)
			}
			return 0
		}
	case wmColorEdit, wmColorStatic:
		if s := w.childByHandle(lp); s != nil && s.edit != nil {
			t := w.options.Theme
			if w.editBrush == 0 {
				w.editBrush = win32.Brush(t.Search.ColorRef())
			}
			win32.EditColors(wp, t.Text.ColorRef(), t.Search.ColorRef())
			return w.editBrush
		}
	case wmWheel:
		if w.overlay.view != nil {
			w.overlayWheel(int(int16(wp >> 16)))
			return 0
		}
		if v, ok := w.view.(WheelView); ok {
			v.Wheel(win32.ClientPoint(hwnd, mousePoint(lp)), int(int16(wp>>16)))
			w.Invalidate()
			return 0
		}
	case wmNCCalc:
		return 0
	case wmErase:
		return 1
	case wmSize:
		w.resetLayout()
		if wp == 1 { // SIZE_MINIMIZED has no visible frame.
			w.invalidateAccessibility()
			w.armIdleReclaim()
			return 0
		}
		if w.idleReclaimEligible() {
			w.armIdleReclaim()
		} else {
			w.cancelIdleReclaim()
		}
		w.syncWindowShadow()
		w.Invalidate()
		return 0
	case wmMinMax:
		m := win32.MessageData[win32.MinMax](lp)
		monitor, work := win32.WorkArea(hwnd)
		m.MaxPosition = gfx.Point{X: work.Left - monitor.Left, Y: work.Top - monitor.Top}
		m.MaxSize = gfx.Point{X: work.Right - work.Left, Y: work.Bottom - work.Top}
		m.MinTrack = gfx.Point{X: min(m.MaxSize.X, w.px(w.options.MinWidth)), Y: min(m.MaxSize.Y, w.px(w.options.MinHeight))}
		return 0
	case wmDPI:
		w.changeDPI(int32(wp & 0xffff))
		if lp != 0 {
			win32.Place(hwnd, *win32.MessageData[gfx.Rect](lp))
		}
		w.Invalidate()
		return 0
	case wmDwmCompositionChanged:
		if w.backdrop != BackdropNone {
			w.applyBackdrop()
			w.Invalidate()
		} else {
			w.effects.shadowKnown = false
			w.syncWindowShadow()
		}
		return 0
	case wmDropFiles:
		paths, pt := win32.ReadDroppedFiles(wp)
		if w.dialog == nil && !w.choosingFile {
			if v, ok := w.view.(DropView); ok {
				v.Drop(w, paths, pt)
				w.Invalidate()
			}
		}
		return 0
	case wmTray:
		w.handleTrayMessage(uint32(wp), lp)
		return 0
	case wmSetCursor:
		if lp&0xffff == 1 { // HTCLIENT
			w.applyCursor()
			return 1
		}
		return win32.Default(hwnd, msg, wp, lp)
	case wmNCHit:
		if w.overlay.view != nil {
			return 1 // HTCLIENT, including the drag strip
		}
		p := win32.ClientPoint(hwnd, mousePoint(lp))
		return w.nonClient(p, win32.Client(hwnd), win32.Zoomed(hwnd))
	case wmPaint:
		var p win32.Paint
		win32.Begin(hwnd, &p)
		if p.DC != 0 && !w.idleReclaimEligible() {
			w.draw(p.DC, win32.Client(hwnd), p.Dirty)
			w.finishAccessibilityFrame(hwnd)
		}
		win32.End(hwnd, &p)
		return 0
	case wmTasks:
		if wp == w.token {
			w.drain()
		}
		return 0
	case wmMoveMouse, wmDown, wmDouble, wmUp, wmLeave, wmCaptureChanged, wmCancel, wmKillFocus, wmKeyDown, wmSysKeyDown:
		if w.handleInput(msg, wp, lp) {
			return 0
		}
	}
	return win32.Default(hwnd, msg, wp, lp)
}
