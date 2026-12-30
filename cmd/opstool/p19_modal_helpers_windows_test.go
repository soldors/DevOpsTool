package main

import (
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
