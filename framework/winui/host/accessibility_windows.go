package host

import (
	"sync/atomic"
	"unsafe"

	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

const wmGetObject = 0x003D

var procClientToScreen = windows.NewLazySystemDLL("user32.dll").NewProc("ClientToScreen")

// Overridable capability hook for simulating missing system UIA functions in tests.
var uiaHostProviderCapable = win32.UIAProviderAvailable

var (
	liveSemanticWindowStates atomic.Int32
	liveSemanticRoutes       atomic.Int32
)

func semanticWindowStateCount() int { return int(liveSemanticWindowStates.Load()) }
func semanticRouteCount() int       { return int(liveSemanticRoutes.Load()) }

// a11yWindowState is per-Window private state (all fields except atomic snapshot
// are touched only on the owning UI thread). COM callbacks never touch this struct.
type a11yWindowState struct {
	snapshot         atomic.Pointer[AccessibilitySnapshot]
	provider         *win32.SimpleProvider
	countedPublished bool
	building         bool
	treeInputs       []win32.UiaTreeNodeInput
	treeRootRect     win32.Rect
	treeFocusID      WidgetID
	treeReady        bool
	treeApplied      bool
}

func rootInputForSnapshot(s *AccessibilitySnapshot) *win32.UIARootInput {
	if s == nil {
		return nil
	}
	return &win32.UIARootInput{
		Name: s.WindowName, Enabled: s.Enabled,
		Focused: s.Focused, Focusable: s.Enabled,
	}
}

// finishAccessibilityFrame updates the immutable semantic snapshot after frame
// completion (called on UI thread immediately after w.draw returns). Non-enabled
// views return immediately without allocating any per-frame semantic state.
func (w *Window) finishAccessibilityFrame(hwnd uintptr) {
	if w == nil {
		return
	}
	av, ok := w.view.(AccessibilityView)
	if !ok {
		if w.a11y != nil {
			w.destroyAccessibility()
		}
		return
	}
	if hwnd == 0 || w.hwnd != hwnd || !win32.IsWindowVisible(hwnd) || win32.IsIconic(hwnd) {
		w.invalidateAccessibility()
		return
	}

	// Calling application code can synchronously reenter WM_GETOBJECT.
	// A nested read may use the last completed snapshot only.
	st := w.ensureAccessibilityState()
	if st.building {
		return
	}
	st.building = true
	defer func() { st.building = false }()
	// Extract current frame values on UI thread; never retain Frame or content slice.
	content := av.AccessibilityContent()
	if w.hwnd != hwnd || !win32.IsWindowVisible(hwnd) || win32.IsIconic(hwnd) {
		w.invalidateAccessibility()
		return
	}
	name := content.WindowName
	if name == "" {
		// Fallback is explicit window title only; never control/value/password/pre-edit text.
		name = w.options.Title
	}
	enabled := content.Enabled && win32.Enabled(hwnd) && w.dialog == nil

	focusCustomID := w.input.focus.id
	if w.overlay.view != nil || w.dialog != nil || !enabled || win32.Focus() != hwnd {
		focusCustomID = 0
	}
	foc := win32.Focus()
	rootFocused := enabled && foc != 0 && (foc == hwnd || win32.Descendant(hwnd, foc))

	fullClient := win32.Client(hwnd)
	clip := w.frame.ClipBounds()

	pt := win32.Point{}
	if procClientToScreen.Find() != nil {
		w.invalidateAccessibility()
		return
	}
	r, _, _ := procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	if r == 0 {
		w.invalidateAccessibility()
		return
	}

	nativeIDs := make([]WidgetID, 0, len(w.children))
	for id, slot := range w.children {
		if slot != nil {
			nativeIDs = append(nativeIDs, id)
		}
	}

	ovBounds := w.overlay.bounds
	hasOv := w.overlay.view != nil && !a11yRectEmpty(ovBounds)

	snap := buildAccessibilitySnapshot(a11yBuildInput{
		WindowName:     name,
		Enabled:        enabled,
		Focused:        rootFocused,
		Nodes:          content.Nodes, // builder copies fields into fresh slice
		NativeChildIDs: nativeIDs,
		ClipRect:       clip,
		ClientRect:     fullClient,
		HasOverlay:     hasOv,
		OverlayRect:    ovBounds,
		FocusID:        focusCustomID,
		OriginX:        pt.X,
		OriginY:        pt.Y,
	})
	st.snapshot.Store(snap)
	if !st.countedPublished {
		st.countedPublished = true
		liveSemanticRoutes.Add(1)
	}
	if st.provider != nil {
		st.provider.StoreRoot(hwnd, rootInputForSnapshot(snap))
	}
	w.updateAccessibilityTreeFrame(st, enabled, nativeIDs, fullClient, clip, hasOv, ovBounds, focusCustomID, pt.X, pt.Y)
}

func (w *Window) ensureAccessibilityState() *a11yWindowState {
	if w.a11y == nil {
		w.a11y = &a11yWindowState{}
		liveSemanticWindowStates.Add(1)
	}
	return w.a11y
}

// invalidateAccessibility invalidates the published snapshot and any root provider
// state without releasing external COM references. Runs on UI thread.
func (w *Window) invalidateAccessibility() {
	if w == nil || w.a11y == nil {
		return
	}
	st := w.a11y
	st.snapshot.Store(nil)
	if st.countedPublished {
		st.countedPublished = false
		liveSemanticRoutes.Add(-1)
	}
	if st.provider != nil {
		st.provider.Invalidate() // lock-free; external queries now return E_ELEMENTNOTAVAILABLE
	}
	st.treeApplied = false
}

// destroyAccessibility invalidates the snapshot/provider first (lock-free), then
// releases the window-owned COM reference. External COM references and UIA's own
// proxy references keep the pinned object alive and receive E_ELEMENTNOTAVAILABLE
// until their final COM Release. Runs on UI thread.
func (w *Window) destroyAccessibility() {
	if w == nil || w.a11y == nil {
		return
	}
	st := w.a11y
	w.invalidateAccessibility() // invalidate before any system call or lock
	if st.provider != nil {
		// Invalidate atomically first (lock-free), then release window-owned ref.
		// UIA owns references on its proxy (released when real UIA client releases
		// its element and on window teardown); external clients release via Release.
		st.provider.Invalidate()
		st.provider.Release()
		st.provider = nil
	}
	liveSemanticWindowStates.Add(-1)
	w.a11y = nil
}

// handleA11yGetObject handles WM_GETOBJECT for explicitly opted-in HWNDs and valid
// UIA root requests only. Any other case returns handled=false so app_windows.go
// falls through to system default handling (win32.Default).
func (w *Window) handleA11yGetObject(hwnd, wParam, lParam uintptr) (ret uintptr, handled bool) {
	if w == nil || hwnd == 0 || w.hwnd != hwnd || w.view == nil {
		return 0, false
	}
	// UiaRootObjectId (-25) only; OBJID_CLIENT (-4) and MSAA/other IDs stay default.
	if int32(lParam) != win32.UIARootObjectID {
		return 0, false
	}
	if _, ok := w.view.(AccessibilityView); !ok {
		return 0, false
	}
	if !uiaHostProviderCapable() {
		return 0, false
	}
	if !win32.IsWindowVisible(hwnd) || win32.IsIconic(hwnd) {
		return 0, false
	}

	p := w.ensureA11yRootProvider()
	if p == nil {
		return 0, false
	}
	r, ok := win32.UiaReturnProvider(hwnd, wParam, lParam, p)
	if !ok || r == 0 {
		// Do not hand out our provider token on failure; use system default.
		return 0, false
	}
	return r, true
}

// ensureA11yRootProvider returns the cached root SimpleProvider for an enabled
// window, creating it lazily on UI thread. Also used by pure lifecycle/refcount
// tests to obtain the exact provider without minting an UiaReturnRawElementProvider
// token (tokens are meant to be consumed by real UIA clients).
func (w *Window) ensureA11yRootProvider() *win32.SimpleProvider {
	if w == nil || w.hwnd == 0 {
		return nil
	}
	if _, ok := w.view.(AccessibilityView); !ok {
		return nil
	}
	st := w.ensureAccessibilityState()
	snap := st.snapshot.Load()
	if snap == nil {
		w.finishAccessibilityFrame(w.hwnd)
		snap = st.snapshot.Load()
		if snap == nil {
			return nil
		}
	}
	if st.provider == nil {
		if _, isTree := w.view.(AccessibilityTreeView); isTree {
			st.provider = win32.NewFragmentRootProvider(w.hwnd, rootInputForSnapshot(snap))
		} else {
			st.provider = win32.NewSimpleProvider(w.hwnd, rootInputForSnapshot(snap))
		}
	} else {
		st.provider.StoreRoot(w.hwnd, rootInputForSnapshot(snap))
	}
	if st.treeReady && !st.treeApplied {
		st.provider.StoreTree(st.treeRootRect, uint64(st.treeFocusID), st.treeInputs)
		st.treeApplied = true
	}
	return st.provider
}
