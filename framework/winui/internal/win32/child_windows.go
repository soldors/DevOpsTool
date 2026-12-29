package win32

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	sendMessage     = user.NewProc("SendMessageW")
	getTextLength   = user.NewProc("GetWindowTextLengthW")
	getText         = user.NewProc("GetWindowTextW")
	setText         = user.NewProc("SetWindowTextW")
	getFocus        = user.NewProc("GetFocus")
	setFocus        = user.NewProc("SetFocus")
	getParent       = user.NewProc("GetParent")
	enableWindow    = user.NewProc("EnableWindow")
	activeWindow    = user.NewProc("GetActiveWindow")
	setActive       = user.NewProc("SetActiveWindow")
	setRegion       = user.NewProc("SetWindowRgn")
	createRegion    = gdi.NewProc("CreateRectRgn")
	combineRegion   = gdi.NewProc("CombineRgn")
	createBrush     = gdi.NewProc("CreateSolidBrush")
	background      = gdi.NewProc("SetBkColor")
	controls        = windows.NewLazySystemDLL("comctl32.dll")
	subclass        = controls.NewProc("SetWindowSubclass")
	removeSubclass  = controls.NewProc("RemoveWindowSubclass")
	defaultSubclass = controls.NewProc("DefSubclassProc")
	imm             = windows.NewLazySystemDLL("imm32.dll")
	imeContext      = imm.NewProc("ImmGetContext")
	imeNotify       = imm.NewProc("ImmNotifyIME")
	imeRelease      = imm.NewProc("ImmReleaseContext")
)

func CreateEdit(parent uintptr) (uintptr, error) {
	return EditMode{}.Create(parent)
}

// EditMode groups options that apply when the native control is created.
type EditMode struct {
	Multiline, Password, ReadOnly bool
}

func (m EditMode) Create(parent uintptr) (uintptr, error) {
	name, _ := windows.UTF16PtrFromString("EDIT")
	instance, _, _ := module.Call(0)
	style := uintptr(1<<30 | 1<<16) // WS_CHILD | WS_TABSTOP
	if m.Multiline {
		// Word wrap, ES_MULTILINE | ES_AUTOVSCROLL | ES_WANTRETURN | WS_VSCROLL.
		style |= 4 | 64 | 4096 | 1<<21
	} else {
		style |= 128 // ES_AUTOHSCROLL
	}
	if m.Password {
		style |= 32 // ES_PASSWORD
	}
	if m.ReadOnly {
		style |= 2048 // ES_READONLY
	}
	h, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(name)), 0, style, 0, 0, 1, 1, parent, 0, instance, 0)
	if h == 0 {
		return 0, err
	}
	Send(h, 0xc5, 32767, 0) // EM_SETLIMITTEXT
	return h, nil
}

func Send(h, msg, wp, lp uintptr) uintptr {
	v, _, _ := sendMessage.Call(h, msg, wp, lp)
	return v
}
func Focus() uintptr           { h, _, _ := getFocus.Call(); return h }
func SetFocus(h uintptr)       { setFocus.Call(h) }
func Parent(h uintptr) uintptr { v, _, _ := getParent.Call(h); return v }
func Enable(h uintptr, yes bool) {
	var flag uintptr
	if yes {
		flag = 1
	}
	enableWindow.Call(h, flag)
}
func Active() uintptr    { h, _, _ := activeWindow.Call(); return h }
func Activate(h uintptr) { setActive.Call(h) }
func Bind(h, proc, id, token uintptr) bool {
	ok, _, _ := subclass.Call(h, proc, id, token)
	return ok != 0
}
func Unbind(h, proc, id uintptr) { removeSubclass.Call(h, proc, id) }
func ChildDefault(h, msg, wp, lp uintptr) uintptr {
	v, _, _ := defaultSubclass.Call(h, msg, wp, lp)
	return v
}
func CancelIME(h uintptr) {
	ctx, _, _ := imeContext.Call(h)
	if ctx != 0 {
		imeNotify.Call(ctx, 0x15, 4, 0) // NI_COMPOSITIONSTR, CPS_CANCEL
		imeRelease.Call(h, ctx)
	}
}

func SetText(h uintptr, s string) bool {
	buf, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return false
	}
	ok, _, _ := setText.Call(h, uintptr(unsafe.Pointer(buf)))
	return ok != 0
}
func ControlText(h uintptr) string {
	n, _, _ := getTextLength.Call(h)
	if int32(n) <= 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	getText.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf)
}
func Brush(c COLORREF) uintptr { v, _, _ := createBrush.Call(uintptr(c)); return v }
func ReleaseBrush(h uintptr) {
	if h != 0 {
		deleteObject.Call(h)
	}
}
func EditColors(dc uintptr, ink, fill COLORREF) {
	setTextColor.Call(dc, uintptr(ink))
	background.Call(dc, uintptr(fill))
}
func GetDC(h uintptr) uintptr { d, _, _ := getDC.Call(h); return d }
func ReleaseDC(h, dc uintptr) { releaseDC.Call(h, dc) }
func Refresh(h uintptr)       { invalidate.Call(h, 0, 1); update.Call(h) }

// ClipChild subtracts an in-client overlay from the viewport. Windows takes
// ownership of the combined region only if SetWindowRgn succeeds.
func ClipChild(h uintptr, box, cut, hole Rect) bool {
	if cut.Left >= cut.Right || cut.Top >= cut.Bottom {
		return false
	}
	var rgn uintptr
	if cut != box || hole != (Rect{}) {
		rgn, _, _ = createRegion.Call(uintptr(cut.Left-box.Left), uintptr(cut.Top-box.Top), uintptr(cut.Right-box.Left), uintptr(cut.Bottom-box.Top))
		if rgn == 0 {
			return false
		}
		if hole != (Rect{}) {
			mask, _, _ := createRegion.Call(uintptr(hole.Left-box.Left), uintptr(hole.Top-box.Top), uintptr(hole.Right-box.Left), uintptr(hole.Bottom-box.Top))
			if mask == 0 {
				deleteObject.Call(rgn)
				return false
			}
			kind, _, _ := combineRegion.Call(rgn, rgn, mask, 4) // RGN_DIFF
			deleteObject.Call(mask)
			if kind == 0 {
				deleteObject.Call(rgn)
				return false
			}
		}
	}
	if ok, _, _ := setRegion.Call(h, rgn, 0); ok == 0 {
		if rgn != 0 {
			deleteObject.Call(rgn)
		}
		return false
	}
	return true
}

func PositionChild(h uintptr, box, cut Rect) bool {
	if !ClipChild(h, box, cut, Rect{}) {
		return false
	}
	// SWP_NOZORDER | SWP_NOACTIVATE | SWP_NOREDRAW. The host paints both
	// the uncovered background and the child after the layout is complete.
	ok, _, _ := setPos.Call(h, 0, uintptr(box.Left), uintptr(box.Top), uintptr(box.Right-box.Left), uintptr(box.Bottom-box.Top), 4|16|8)
	return ok != 0
}
