package win32

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shellDrag       = windows.NewLazySystemDLL("shell32.dll")
	dragAcceptFiles = shellDrag.NewProc("DragAcceptFiles")
	dragQueryFile   = shellDrag.NewProc("DragQueryFileW")
	dragQueryPoint  = shellDrag.NewProc("DragQueryPoint")
	dragFinish      = shellDrag.NewProc("DragFinish")
)

// AcceptFiles registers whether hwnd accepts files dropped from Explorer.
func AcceptFiles(hwnd uintptr, accept bool) {
	if hwnd == 0 {
		return
	}
	var on uintptr
	if accept {
		on = 1
	}
	dragAcceptFiles.Call(hwnd, on)
}

// AcceptsFiles reports the WS_EX_ACCEPTFILES style set by DragAcceptFiles.
func AcceptsFiles(hwnd uintptr) bool {
	return hwnd != 0 && getExStyle(hwnd)&(1<<4) != 0
}

// ReadDroppedFiles reads all Unicode paths and the client-area drop point
// from an HDROP. It always calls DragFinish, including on empty or malformed
// drops, so the shell allocation cannot leak.
func ReadDroppedFiles(hDrop uintptr) (paths []string, pt Point) {
	if hDrop == 0 {
		return nil, Point{}
	}
	defer dragFinish.Call(hDrop)
	ok, _, _ := dragQueryPoint.Call(hDrop, uintptr(unsafe.Pointer(&pt)))
	if ok == 0 {
		pt = Point{}
	}
	count, _, _ := dragQueryFile.Call(hDrop, ^uintptr(0), 0, 0)
	if count == 0 || count > 1<<20 {
		return nil, pt
	}
	paths = make([]string, 0, int(count))
	for i := uintptr(0); i < count; i++ {
		n, _, _ := dragQueryFile.Call(hDrop, i, 0, 0)
		if n == 0 {
			continue
		}
		buf := make([]uint16, int(n)+1)
		got, _, _ := dragQueryFile.Call(hDrop, i, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if got == 0 || int(got) > len(buf) {
			continue
		}
		paths = append(paths, windows.UTF16ToString(buf[:got]))
	}
	return paths, pt
}
