package win32

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var caretInfo = user.NewProc("GetGUIThreadInfo")
var caretOrigin = user.NewProc("ClientToScreen")

// EditCaret queries only the calling UI thread and never creates a caret.
func EditCaret(hwnd uintptr) (Rect, Point, bool) {
	var info struct {
		Size, Flags                                        uint32
		Active, Focus, Capture, MenuOwner, MoveSize, Caret uintptr
		Bounds                                             Rect
	}
	info.Size = uint32(unsafe.Sizeof(info))
	var origin Point
	ok, _, _ := caretInfo.Call(uintptr(windows.GetCurrentThreadId()), uintptr(unsafe.Pointer(&info)))
	if ok == 0 || hwnd == 0 || info.Focus != hwnd || info.Caret != hwnd {
		return Rect{}, Point{}, false
	}
	ok, _, _ = caretOrigin.Call(hwnd, uintptr(unsafe.Pointer(&origin)))
	return info.Bounds, origin, ok != 0
}
