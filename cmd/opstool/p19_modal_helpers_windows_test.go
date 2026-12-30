package main

import (
	"github.com/soldors/winui/gfx"
	"testing"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

var p19FindWindowEx = user32.NewProc("FindWindowExW")
var p19GetWindowText = user32.NewProc("GetWindowTextW")

// p19OwnedModalEdits enumerates the native EDIT children of the currently
// owned WinUI modal in creation/Z order without reaching into host internals.
func p19OwnedModalEdits(t *testing.T, d *nativeWindow) []uintptr {
	t.Helper()
	h := snapshotOwnedModal(t, d)
	cls, _ := windows.UTF16PtrFromString("EDIT")
	var out []uintptr
	var prev uintptr
	for len(out) < 256 {
		e, _, _ := p19FindWindowEx.Call(h, prev, uintptr(unsafe.Pointer(cls)), 0)
		if e == 0 {
			break
		}
		out = append(out, e)
		prev = e
	}
	return out
}

func p19SetEditText(edit uintptr, text string) {
	if edit == 0 {
		return
	}
	wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
}

func p19SendKey(h uintptr, vk, flags uintptr) {
	if h != 0 {
		wapi.SendMessageW(h, wapi.WM_KEYDOWN, vk, flags)
	}
}

func p19WaitUntil(t *testing.T, timeout time.Duration, cond func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal(message)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func p19FocusWindow() uintptr {
	h, _, _ := user32.NewProc("GetFocus").Call()
	return h
}

func p19WindowText(h uintptr) string {
	if h == 0 {
		return ""
	}
	var buf [512]uint16
	n, _, _ := p19GetWindowText.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func p19ControlRect(hwnd, parent uintptr) (int32, int32, int32, int32) {
	var r wapi.RECT
	if !wapi.GetWindowRect(hwnd, &r) {
		return 0, 0, 0, 0
	}
	pt := wapi.POINT{X: r.Left, Y: r.Top}
	user32.NewProc("ScreenToClient").Call(parent, uintptr(unsafe.Pointer(&pt)))
	return pt.X, pt.Y, r.Right - r.Left, r.Bottom - r.Top
}

func p19ClickOwnedModalMods(t *testing.T, d *nativeWindow, r gfx.Rect, ctrl, shift bool) {
	t.Helper()
	h := snapshotOwnedModal(t, d)
	if r.Right <= r.Left || r.Bottom <= r.Top {
		t.Fatalf("invalid click bounds: %+v", r)
	}
	point := uintptr((r.Left+r.Right)/2) | uintptr((r.Top+r.Bottom)/2)<<16
	var mods uintptr
	if ctrl {
		mods |= 0x0008
	}
	if shift {
		mods |= 0x0004
	}
	wapi.SendMessageW(h, 0x0201, 1|mods, point)
	wapi.SendMessageW(h, 0x0202, mods, point)
}

func p19Wheel(h uintptr, delta int32) {
	if h == 0 {
		return
	}
	wapi.SendMessageW(h, 0x020A, uintptr(uint16(int16(delta)))<<16, 0)
}

// p19SetShiftState sets the calling thread's keyboard state without posting
// global input, so host win32.Shift() sees the modifier deterministically.
func p19SetShiftState(down bool) {
	var state [256]byte
	if down {
		state[0x10] = 0x80 // VK_SHIFT
		state[0xA0] = 0x80 // VK_LSHIFT
	}
	user32.NewProc("SetKeyboardState").Call(uintptr(unsafe.Pointer(&state[0])))
}

func p19VisibleModalEdits(t *testing.T, d *nativeWindow) []uintptr {
	t.Helper()
	var out []uintptr
	for _, e := range p19OwnedModalEdits(t, d) {
		if wapi.IsWindowVisible(e) {
			out = append(out, e)
		}
	}
	return out
}

// p19VisibleEditInRect returns the currently visible native EDIT whose center
// lies inside shell (a logical shell rectangle stored by the view).
func p19VisibleEditInRect(t *testing.T, d *nativeWindow, shell gfx.Rect) uintptr {
	t.Helper()
	h := snapshotOwnedModal(t, d)
	for _, e := range p19OwnedModalEdits(t, d) {
		if !wapi.IsWindowVisible(e) {
			continue
		}
		x, y, w, hh := p19ControlRect(e, h)
		cx, cy := x+w/2, y+hh/2
		if cx >= shell.Left && cx < shell.Right && cy >= shell.Top && cy < shell.Bottom {
			return e
		}
	}
	t.Fatalf("no visible native edit in shell %+v", shell)
	return 0
}

func p19VisibleEditWithText(t *testing.T, d *nativeWindow, value string) uintptr {
	t.Helper()
	for _, e := range p19OwnedModalEdits(t, d) {
		if wapi.IsWindowVisible(e) && nativeEditText(e) == value {
			return e
		}
	}
	t.Fatalf("no visible native edit with text %q", value)
	return 0
}

func p19ResizeModal(t *testing.T, d *nativeWindow, h uintptr, widthDip, heightDip int32) {
	t.Helper()
	w := d.modal.winuiWin
	if w == nil {
		t.Fatal("modal window missing")
	}
	dpi := w.DPI()
	wapi.MoveWindow(h, 0, 0, (widthDip*dpi+48)/96, (heightDip*dpi+48)/96, false)
	if w.Snapshot() == nil {
		t.Fatal("modal snapshot after resize failed")
	}
}
