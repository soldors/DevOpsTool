package win32

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Only procedure addresses are shared. The host owns the class procedure,
// per-window token, dispatch and lifetime.
var (
	module           = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
	registerClass    = user.NewProc("RegisterClassExW")
	loadCursor       = user.NewProc("LoadCursorW")
	createWindow     = user.NewProc("CreateWindowExW")
	getMessage       = user.NewProc("GetMessageW")
	translateMessage = user.NewProc("TranslateMessage")
	dispatchMessage  = user.NewProc("DispatchMessageW")
	getClient        = user.NewProc("GetClientRect")
	isEnabled        = user.NewProc("IsWindowEnabled")
	isChild          = user.NewProc("IsChild")
	foreground       = user.NewProc("GetForegroundWindow")
	getBounds        = user.NewProc("GetWindowRect")
	getMonitor       = user.NewProc("MonitorFromWindow")
	monitorInfo      = user.NewProc("GetMonitorInfoW")
	setPos           = user.NewProc("SetWindowPos")
	screenToClient   = user.NewProc("ScreenToClient")
	getDPI           = user.NewProc("GetDpiForWindow")
	setAwarenessV2   = user.NewProc("SetProcessDpiAwarenessContext")
	shcore           = windows.NewLazySystemDLL("shcore.dll")
	setAwareness     = shcore.NewProc("SetProcessDpiAwareness")
	monitorDPI       = shcore.NewProc("GetDpiForMonitor")
	setSystemAware   = user.NewProc("SetProcessDPIAware")
	deviceCaps       = gdi.NewProc("GetDeviceCaps")
	getData          = longProc("Get")
	setData          = longProc("Set")
	beginPaint       = user.NewProc("BeginPaint")
	endPaint         = user.NewProc("EndPaint")
	invalidate       = user.NewProc("InvalidateRect")
	trackMouse       = user.NewProc("TrackMouseEvent")
	isZoomed         = user.NewProc("IsZoomed")
	postMessage      = user.NewProc("PostMessageW")
	fillRect         = user.NewProc("FillRect")
	stock            = gdi.NewProc("GetStockObject")
	setBrush         = gdi.NewProc("SetDCBrushColor")
	defProc          = user.NewProc("DefWindowProcW")
	show             = user.NewProc("ShowWindow")
	destroy          = user.NewProc("DestroyWindow")
	update           = user.NewProc("UpdateWindow")
	capture          = user.NewProc("SetCapture")
	getCapture       = user.NewProc("GetCapture")
	releaseCapture   = user.NewProc("ReleaseCapture")
	keyState         = user.NewProc("GetKeyState")
	setLayeredAttr   = user.NewProc("SetLayeredWindowAttributes")
	getLayeredAttr   = user.NewProc("GetLayeredWindowAttributes")
)

func longProc(prefix string) *windows.LazyProc {
	if unsafe.Sizeof(uintptr(0)) == 4 {
		return user.NewProc(prefix + "WindowLongW")
	}
	return user.NewProc(prefix + "WindowLongPtrW")
}

// GWLP_USERDATA holds an opaque integer, never a Go pointer.
func Token(hwnd uintptr) uintptr   { n, _, _ := getData.Call(hwnd, ^uintptr(20)); return n }
func SetToken(hwnd, token uintptr) { setData.Call(hwnd, ^uintptr(20), token) }

// GWL_EXSTYLE is a negative index, kept as a uintptr like Token's GWLP_USERDATA.
func getExStyle(hwnd uintptr) uintptr {
	if hwnd == 0 {
		return 0
	}
	ex, _, _ := getData.Call(hwnd, ^uintptr(19))
	return ex
}

const (
	wsExLayered = uintptr(1 << 19)
	lwaAlpha    = uintptr(2)
)

// SetWindowOpacity makes the whole window (including native child windows)
// uniformly translucent with one layered-window alpha value. Alpha 0 and 255
// mean fully opaque and restore an ordinary non-layered window so there is no
// extra composition cost. Values 1..254 require WS_EX_LAYERED and are applied
// before the window is shown by the host.
func SetWindowOpacity(hwnd uintptr, alpha uint8) bool {
	if hwnd == 0 {
		return false
	}
	ex := getExStyle(hwnd)
	layered := ex&wsExLayered != 0
	if alpha == 0 || alpha == 255 {
		if layered {
			if ok, _, _ := setLayeredAttr.Call(hwnd, 0, 255, lwaAlpha); ok == 0 {
				return false
			}
			setData.Call(hwnd, ^uintptr(19), ex&^wsExLayered)
		}
		return getExStyle(hwnd)&wsExLayered == 0
	}
	if !layered {
		setData.Call(hwnd, ^uintptr(19), ex|wsExLayered)
		if getExStyle(hwnd)&wsExLayered == 0 {
			return false
		}
	}
	ok, _, _ := setLayeredAttr.Call(hwnd, 0, uintptr(alpha), lwaAlpha)
	return ok != 0
}

// WindowOpacity reports the effective layered alpha and whether the window
// currently carries WS_EX_LAYERED. A non-layered window is fully opaque (255).
func WindowOpacity(hwnd uintptr) (alpha uint8, layered bool) {
	if hwnd == 0 || getExStyle(hwnd)&wsExLayered == 0 {
		return 255, false
	}
	var key uint32
	var value uint8
	var flags uint32
	ok, _, _ := getLayeredAttr.Call(hwnd, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&value)), uintptr(unsafe.Pointer(&flags)))
	if ok == 0 || flags&uint32(lwaAlpha) == 0 {
		return 255, true
	}
	return value, true
}

// MessageData is valid only during a synchronous callback with pointer lParam.
func MessageData[T any](lparam uintptr) *T { return *(**T)(unsafe.Pointer(&lparam)) }

type windowClass struct {
	size, style                   uint32
	proc                          uintptr
	classBytes, windowBytes       int32
	instance, icon, cursor, brush uintptr
	menu, name                    *uint16
	smallIcon                     uintptr
}

const (
	className      = "Soldors.WinUI.Host.1"
	modalClassName = "Soldors.WinUI.Modal.1"
)

func Register(callback any) error {
	name, _ := windows.UTF16PtrFromString(className)
	var c windowClass
	c.size = uint32(unsafe.Sizeof(c))
	c.style = 8 // CS_DBLCLKS, including caption double-clicks
	c.proc = windows.NewCallback(callback)
	c.instance, _, _ = module.Call(0)
	c.cursor, _, _ = loadCursor.Call(0, 32512)
	c.name = name
	if id, _, err := registerClass.Call(uintptr(unsafe.Pointer(&c))); id == 0 {
		return err
	}
	// Owned popups alone request the system shadow. The user can disable
	// shadows, so the host also paints a theme border inside the client area.
	c.name, _ = windows.UTF16PtrFromString(modalClassName)
	c.style |= 1 << 17 // CS_DROPSHADOW
	if id, _, err := registerClass.Call(uintptr(unsafe.Pointer(&c))); id == 0 {
		return err
	}
	return nil
}

func Create(title string, token uintptr, bounds Rect, owner uintptr) (uintptr, error) {
	text, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return 0, err
	}
	class := className
	if owner != 0 {
		class = modalClassName
	}
	name, _ := windows.UTF16PtrFromString(class)
	instance, _, _ := module.Call(0)
	// WS_POPUP | WS_THICKFRAME | WS_SYSMENU | WS_MINIMIZEBOX | WS_MAXIMIZEBOX
	var ex uintptr
	var style uintptr = 1<<31 | 1<<19 | 1<<25 // popup, system menu, WS_CLIPCHILDREN
	if owner == 0 {
		style |= 1<<18 | 1<<17 | 1<<16
	} else {
		ex = 128 // WS_EX_TOOLWINDOW
	}
	h, _, err := createWindow.Call(ex, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(text)), style,
		uintptr(bounds.Left), uintptr(bounds.Top), uintptr(bounds.Right-bounds.Left), uintptr(bounds.Bottom-bounds.Top), owner, 0, instance, token)
	if h == 0 {
		return 0, err
	}
	return h, nil
}

type message struct {
	window  uintptr
	id      uint32
	wp, lp  uintptr
	time    uint32
	point   Point
	private uint32
}

func Pump() (bool, error) {
	var m message
	n, _, err := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
	if int32(n) == -1 {
		return false, err
	}
	if n == 0 {
		return false, nil
	}
	translateMessage.Call(uintptr(unsafe.Pointer(&m)))
	dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	return true, nil
}

func Default(hwnd, msg, wp, lp uintptr) uintptr {
	ret, _, _ := defProc.Call(hwnd, msg, wp, lp)
	return ret
}

func Post(hwnd, msg, wp uintptr) bool { ok, _, _ := postMessage.Call(hwnd, msg, wp, 0); return ok != 0 }
func Show(hwnd, cmd uintptr)          { show.Call(hwnd, cmd) }
func Destroy(hwnd uintptr)            { destroy.Call(hwnd) }
func Update(hwnd uintptr)             { update.Call(hwnd) }
func Invalidate(hwnd uintptr)         { invalidate.Call(hwnd, 0, 0) }

// InvalidateRect marks only r (physical client pixels) for painting without
// erasing the background. Windows unions later invalidations, so a pending
// full-client update is never reduced by a subsequent partial rectangle.
func InvalidateRect(hwnd uintptr, r Rect) {
	if hwnd == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	invalidate.Call(hwnd, uintptr(unsafe.Pointer(&r)), 0)
}
func Zoomed(hwnd uintptr) bool { v, _, _ := isZoomed.Call(hwnd); return v != 0 }
func Capture(hwnd uintptr)     { capture.Call(hwnd) }
func ReleaseCapture(hwnd uintptr) {
	if current, _, _ := getCapture.Call(); current == hwnd && hwnd != 0 {
		releaseCapture.Call()
	}
}
func Shift() bool   { v, _, _ := keyState.Call(16); return int16(v) < 0 }
func Control() bool { v, _, _ := keyState.Call(17); return int16(v) < 0 }
func Alt() bool     { v, _, _ := keyState.Call(18); return int16(v) < 0 }

func WatchLeave(hwnd uintptr) bool {
	t := struct {
		size, flags uint32
		window      uintptr
		timeout     uint32
	}{flags: 2, window: hwnd}
	t.size = uint32(unsafe.Sizeof(t))
	ok, _, _ := trackMouse.Call(uintptr(unsafe.Pointer(&t)))
	return ok != 0
}

func ClientPoint(hwnd uintptr, p Point) Point {
	screenToClient.Call(hwnd, uintptr(unsafe.Pointer(&p)))
	return p
}
func Client(hwnd uintptr) (r Rect) { getClient.Call(hwnd, uintptr(unsafe.Pointer(&r))); return }
func Bounds(hwnd uintptr) (r Rect) { getBounds.Call(hwnd, uintptr(unsafe.Pointer(&r))); return }
func Place(hwnd uintptr, r Rect) {
	setPos.Call(hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 4|16)
}

type MinMax struct {
	Reserved, MaxSize, MaxPosition, MinTrack, MaxTrack Point
}

func WorkArea(hwnd uintptr) (monitor, work Rect) {
	h, _, _ := getMonitor.Call(hwnd, 2)
	var m struct {
		size          uint32
		monitor, work Rect
		flags         uint32
	}
	m.size = uint32(unsafe.Sizeof(m))
	if ok, _, _ := monitorInfo.Call(h, uintptr(unsafe.Pointer(&m))); ok == 0 {
		fallback := Rect{Right: 1024, Bottom: 768}
		return fallback, fallback
	}
	return m.monitor, m.work
}

func EnableDPI() {
	if setAwarenessV2.Find() == nil {
		if ok, _, _ := setAwarenessV2.Call(^uintptr(3)); ok != 0 {
			return
		}
	}
	if setAwareness.Find() == nil {
		if hr, _, _ := setAwareness.Call(2); hr == 0 {
			return
		}
	}
	setSystemAware.Call()
}
func DPI(hwnd uintptr) int32 {
	if hwnd != 0 && getDPI.Find() == nil {
		if n, _, _ := getDPI.Call(hwnd); n != 0 {
			return int32(n)
		}
	}
	if monitorDPI.Find() == nil {
		h, _, _ := getMonitor.Call(hwnd, 2)
		var x, y uint32
		if hr, _, _ := monitorDPI.Call(h, 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y))); hr == 0 && x != 0 {
			return int32(x)
		}
	}
	dc := ScreenDC()
	defer ReleaseScreenDC(dc)
	n, _, _ := deviceCaps.Call(dc, 88)
	if n == 0 {
		return 96
	}
	return int32(n)
}

type Paint struct {
	DC              uintptr
	erase           int32
	Dirty           Rect
	restore, update int32
	reserved        [32]byte
}

func Begin(hwnd uintptr, p *Paint) { beginPaint.Call(hwnd, uintptr(unsafe.Pointer(p))) }
func End(hwnd uintptr, p *Paint)   { endPaint.Call(hwnd, uintptr(unsafe.Pointer(p))) }

func Fill(dc uintptr, r Rect, c COLORREF) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	brush, _, _ := stock.Call(18)
	old, _, _ := setBrush.Call(dc, uintptr(c))
	fillRect.Call(dc, uintptr(unsafe.Pointer(&r)), brush)
	setBrush.Call(dc, old)
}

func Enabled(hwnd uintptr) bool             { ok, _, _ := isEnabled.Call(hwnd); return ok != 0 }
func Descendant(parent, child uintptr) bool { ok, _, _ := isChild.Call(parent, child); return ok != 0 }
func Foreground() uintptr                   { h, _, _ := foreground.Call(); return h }
func WindowThread(hwnd uintptr) uint32 {
	thread, _ := windows.GetWindowThreadProcessId(windows.HWND(hwnd), nil)
	return thread
}
