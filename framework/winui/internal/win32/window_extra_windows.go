package win32

import (
	"encoding/binary"
	"errors"
	"runtime"
	"unsafe"
)

type Cursor uint8

const (
	CursorArrow Cursor = iota
	CursorHand
	CursorIBeam
	CursorSizeWE
	CursorSizeNS
)

var cursorIDs = [...]uintptr{32512, 32649, 32513, 32644, 32645}

var (
	setCursorProc          = user.NewProc("SetCursor")
	getCursorPosProc       = user.NewProc("GetCursorPos")
	getSystemMetricsProc   = user.NewProc("GetSystemMetrics")
	createIconResourceProc = user.NewProc("CreateIconFromResourceEx")
	copyIconProc           = user.NewProc("CopyIcon")
	destroyIconProc        = user.NewProc("DestroyIcon")
	monitorFromRectProc    = user.NewProc("MonitorFromRect")
	getWindowPlacementProc = user.NewProc("GetWindowPlacement")
	loadIconProc           = user.NewProc("LoadIconW")
	isWindowVisibleProc    = user.NewProc("IsWindowVisible")
	isIconicProc           = user.NewProc("IsIconic")
	setForegroundProc      = user.NewProc("SetForegroundWindow")
)

// SetCursor selects one of the shared Windows system cursors. The ordinal
// handle is owned by Windows; callers must not DestroyCursor it.
func SetCursor(c Cursor) bool {
	i := int(c)
	if i < 0 || i >= len(cursorIDs) {
		i = int(CursorArrow)
	}
	h, _, _ := loadCursor.Call(0, cursorIDs[i])
	if h == 0 {
		return false
	}
	setCursorProc.Call(h)
	return true
}

// CursorPosition returns the screen position of the pointer for WM_SETCURSOR
// hit testing; a failed call leaves the caller's last pointer position stale.
func CursorPosition() (Point, bool) {
	var p Point
	ok, _, _ := getCursorPosProc.Call(uintptr(unsafe.Pointer(&p)))
	return p, ok != 0
}

func systemMetric(index int32) int32 {
	v, _, _ := getSystemMetricsProc.Call(uintptr(index))
	return int32(v)
}

// SetTopMost changes only the topmost band; geometry and activation stay put.
func SetTopMost(hwnd uintptr, top bool) bool {
	if hwnd == 0 {
		return false
	}
	after := ^uintptr(1) // HWND_NOTOPMOST
	if top {
		after = ^uintptr(0) // HWND_TOPMOST
	}
	ok, _, _ := setPos.Call(hwnd, after, 0, 0, 0, 0, 1|2|16) // NOSIZE|NOMOVE|NOACTIVATE
	return ok != 0
}

func IsTopMost(hwnd uintptr) bool {
	return hwnd != 0 && getExStyle(hwnd)&(1<<3) != 0 // WS_EX_TOPMOST
}

type WindowPlacement struct {
	Length, Flags, ShowCmd   uint32
	MinPosition, MaxPosition Point
	NormalPosition           Rect
}

// GetWindowPlacement returns the restore rectangle even while maximized.
func GetWindowPlacement(hwnd uintptr) (WindowPlacement, bool) {
	var p WindowPlacement
	if hwnd == 0 {
		return p, false
	}
	p.Length = uint32(unsafe.Sizeof(p))
	ok, _, _ := getWindowPlacementProc.Call(hwnd, uintptr(unsafe.Pointer(&p)))
	return p, ok != 0
}

// WorkAreaForRect picks the monitor with the largest intersection with r and
// returns its work rectangle. MONITOR_DEFAULTTONEAREST (2) also handles a
// rectangle that was saved on a disconnected monitor.
func WorkAreaForRect(r Rect) Rect {
	h, _, _ := monitorFromRectProc.Call(uintptr(unsafe.Pointer(&r)), 2)
	if h == 0 {
		h, _, _ = getMonitor.Call(0, 2)
	}
	var info struct {
		size          uint32
		monitor, work Rect
		flags         uint32
	}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := monitorInfo.Call(h, uintptr(unsafe.Pointer(&info))); ok != 0 {
		return info.work
	}
	return Rect{Right: 1024, Bottom: 768}
}

type icoEntry struct {
	width, height int32
	offset, size  uint32
}

func parseICO(data []byte) ([]icoEntry, error) {
	if len(data) < 6 || binary.LittleEndian.Uint16(data[0:2]) != 0 || binary.LittleEndian.Uint16(data[2:4]) != 1 {
		return nil, errors.New("win32: invalid ICO header")
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count <= 0 || count > (len(data)-6)/16 {
		return nil, errors.New("win32: invalid ICO directory")
	}
	entries := make([]icoEntry, 0, count)
	for i := 0; i < count; i++ {
		p := 6 + i*16
		w, h := int32(data[p]), int32(data[p+1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		size := binary.LittleEndian.Uint32(data[p+8 : p+12])
		off := binary.LittleEndian.Uint32(data[p+12 : p+16])
		if size == 0 || uint64(off)+uint64(size) > uint64(len(data)) {
			return nil, errors.New("win32: invalid ICO image range")
		}
		entries = append(entries, icoEntry{w, h, off, size})
	}
	return entries, nil
}

func closestIcon(entries []icoEntry, target int32) icoEntry {
	best := entries[0]
	bestScore := int64(1) << 62
	for _, e := range entries {
		dx, dy := int64(e.width)-int64(target), int64(e.height)-int64(target)
		if dx < 0 {
			dx = -dx
		}
		if dy < 0 {
			dy = -dy
		}
		if score := dx + dy; score < bestScore {
			best, bestScore = e, score
		}
	}
	return best
}

func createICOIcon(data []byte, e icoEntry, target int32) uintptr {
	if target <= 0 {
		target = 32
	}
	ptr := unsafe.Pointer(&data[e.offset])
	h, _, _ := createIconResourceProc.Call(uintptr(ptr), uintptr(e.size), 1, uintptr(3)<<16,
		uintptr(target), uintptr(target), 0)
	runtime.KeepAlive(data)
	return h
}

// SetWindowIconICO parses the ICO directory, loads the entries closest to the
// large and small system metrics through CreateIconFromResourceEx, then sets
// both through WM_SETICON. The caller owns the returned HICONs.
func SetWindowIconICO(hwnd uintptr, data []byte) (large, small uintptr, err error) {
	if hwnd == 0 {
		return 0, 0, errors.New("win32: zero window for icon")
	}
	entries, err := parseICO(data)
	if err != nil {
		return 0, 0, err
	}
	largeTarget, smallTarget := systemMetric(11), systemMetric(49) // SM_CXICON, SM_CXSMICON
	if largeTarget <= 0 {
		largeTarget = 32
	}
	if smallTarget <= 0 {
		smallTarget = 16
	}
	large = createICOIcon(data, closestIcon(entries, largeTarget), largeTarget)
	if large == 0 {
		return 0, 0, errors.New("win32: cannot create large icon")
	}
	small = createICOIcon(data, closestIcon(entries, smallTarget), smallTarget)
	if small == 0 {
		destroyIconProc.Call(large)
		return 0, 0, errors.New("win32: cannot create small icon")
	}
	const wmSetIcon, iconSmall, iconBig = 0x80, 0, 1
	Send(hwnd, wmSetIcon, iconBig, large)
	Send(hwnd, wmSetIcon, iconSmall, small)
	return large, small, nil
}

// CopyIcon returns an independently owned HICON, or zero on failure.
func CopyIcon(icon uintptr) uintptr {
	h, _, _ := copyIconProc.Call(icon)
	return h
}

// DestroyIcon releases an owned HICON.
func DestroyIcon(h uintptr) {
	if h != 0 {
		destroyIconProc.Call(h)
	}
}

// LoadIconICO creates one tray-sized HICON from ICO bytes. The caller owns the
// returned handle and must call DestroyIcon.
func LoadIconICO(data []byte) (uintptr, error) {
	entries, err := parseICO(data)
	if err != nil {
		return 0, err
	}
	target := systemMetric(49) // SM_CXSMICON
	if target <= 0 {
		target = 16
	}
	h := createICOIcon(data, closestIcon(entries, target), target)
	if h == 0 {
		return 0, errors.New("win32: cannot create tray icon")
	}
	return h, nil
}

// DefaultApplicationIcon returns the shared system application icon. It must
// not be destroyed.
func DefaultApplicationIcon() uintptr {
	h, _, _ := loadIconProc.Call(0, 32512) // IDI_APPLICATION
	return h
}

func IsWindowVisible(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	v, _, _ := isWindowVisibleProc.Call(hwnd)
	return v != 0
}

func IsIconic(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	v, _, _ := isIconicProc.Call(hwnd)
	return v != 0
}

func SetForegroundWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	v, _, _ := setForegroundProc.Call(hwnd)
	return v != 0
}
