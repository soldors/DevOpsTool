package win32

import (
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// placement_windows.go — P22 monitor data collection and non-activating window
// placement primitives. All newer exports are guarded by LazyProc.Find(); no
// function changes process-global or thread DPI awareness.

// MonitorInfo is one connected monitor's geometry in physical pixels (when the
// process is per-monitor DPI aware), its effective DPI and optional device name.
type MonitorInfo struct {
	Monitor    Rect
	WorkArea   Rect
	DPI        int32
	DeviceName string
	Primary    bool
}

var (
	enumMonitorsProc = user.NewProc("EnumDisplayMonitors")

	enumMonitorsOnce sync.Once
	enumMonitorsCB   uintptr
	enumMonitorsMu   sync.Mutex
	enumMonitorsBuf  []MonitorInfo
)

// appendEnumMonitor runs synchronously on the thread calling EnumDisplayMonitors
// while enumMonitorsMu is held by CollectMonitors. Never re-locks the mutex.
func appendEnumMonitor(hmon, hdc, rect, lparam uintptr) uintptr {
	if mi, ok := monitorInfoFromHandle(hmon); ok {
		enumMonitorsBuf = append(enumMonitorsBuf, mi)
	}
	return 1 // continue enumeration
}

func monitorInfoFromHandle(hmon uintptr) (MonitorInfo, bool) {
	if hmon == 0 || monitorInfo.Find() != nil {
		return MonitorInfo{}, false
	}
	var info struct {
		Size       uint32
		Monitor    Rect
		Work       Rect
		Flags      uint32
		DeviceName [32]uint16
	}
	info.Size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := monitorInfo.Call(hmon, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return MonitorInfo{}, false
	}
	dpi := monitorEffectiveDPI(hmon)
	return MonitorInfo{
		Monitor:    info.Monitor,
		WorkArea:   info.Work,
		DPI:        dpi,
		DeviceName: windows.UTF16ToString(info.DeviceName[:]),
		Primary:    info.Flags&1 != 0, // MONITORINFOF_PRIMARY
	}, true
}

func monitorEffectiveDPI(hmon uintptr) int32 {
	// GetDpiForMonitor (shcore, Win8.1+) optional; Win7 SP1 falls back to
	// win32.DPI which itself guards GetDpiForWindow and falls back to GetDeviceCaps.
	if hmon != 0 && monitorDPI.Find() == nil {
		var x, y uint32
		if hr, _, _ := monitorDPI.Call(hmon, 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y))); hr == 0 && x != 0 && x <= 4096 {
			return int32(x)
		}
	}
	if d := DPI(0); d > 0 {
		return d
	}
	return 96
}

// CollectMonitors enumerates currently connected monitors with work areas and
// DPI in physical pixels. Returns nil if monitor enumeration is unavailable.
// Never modifies process global DPI and never registers per-call callbacks.
func CollectMonitors() []MonitorInfo {
	enumMonitorsMu.Lock()
	defer enumMonitorsMu.Unlock()

	if enumMonitorsProc.Find() == nil {
		enumMonitorsOnce.Do(func() { enumMonitorsCB = syscall.NewCallback(appendEnumMonitor) })
		enumMonitorsBuf = nil
		enumMonitorsProc.Call(0, 0, enumMonitorsCB, 0)
		out := enumMonitorsBuf
		enumMonitorsBuf = nil
		if len(out) > 0 {
			return out
		}
	}
	// Fallback: primary monitor via MonitorFromWindow(NULL, MONITOR_DEFAULTTOPRIMARY).
	if hmon, _, _ := getMonitor.Call(0, 1); hmon != 0 {
		if mi, ok := monitorInfoFromHandle(hmon); ok {
			return []MonitorInfo{mi}
		}
	}
	return nil
}

// MonitorInfoForRect returns monitor info for the monitor with the largest
// intersection with r (MONITOR_DEFAULTTONEAREST). ok is false if GetMonitorInfo
// fails so callers can fall back instead of using wrong coordinates.
func MonitorInfoForRect(r Rect) (MonitorInfo, bool) {
	if monitorFromRectProc.Find() != nil {
		return MonitorInfo{}, false
	}
	hmon, _, _ := monitorFromRectProc.Call(uintptr(unsafe.Pointer(&r)), 2)
	return monitorInfoFromHandle(hmon)
}

// MonitorInfoForWindow returns monitor info for the monitor nearest to hwnd.
func MonitorInfoForWindow(hwnd uintptr) (MonitorInfo, bool) {
	if hwnd == 0 || getMonitor.Find() != nil {
		return MonitorInfo{}, false
	}
	hmon, _, _ := getMonitor.Call(hwnd, 2) // MONITOR_DEFAULTTONEAREST
	return monitorInfoFromHandle(hmon)
}

// IsToolWindow reports whether hwnd has WS_EX_TOOLWINDOW (GetWindowPlacement
// returns screen coordinates for tool windows and workspace coordinates for
// ordinary top-level windows without WS_EX_TOOLWINDOW).
func IsToolWindow(hwnd uintptr) bool {
	return hwnd != 0 && getExStyle(hwnd)&(1<<7) != 0 // WS_EX_TOOLWINDOW
}

// MoveResizeWindowNoActivate applies a physical screen rectangle without
// changing Z order (including owner Z order) or activation/focus. Flags already
// set for unchanged axes so no redundant SetWindowPos is sent when identical.
func MoveResizeWindowNoActivate(hwnd uintptr, r Rect) bool {
	if hwnd == 0 {
		return false
	}
	width := int64(r.Right) - int64(r.Left)
	height := int64(r.Bottom) - int64(r.Top)
	if width <= 0 || height <= 0 {
		return false
	}
	b := Bounds(hwnd)
	flags := uintptr(4 | 16 | 512) // SWP_NOZORDER | SWP_NOACTIVATE | SWP_NOOWNERZORDER
	samePos := r.Left == b.Left && r.Top == b.Top
	sameSize := width == int64(b.Right)-int64(b.Left) && height == int64(b.Bottom)-int64(b.Top)
	if samePos {
		flags |= 2 // SWP_NOMOVE
	}
	if sameSize {
		flags |= 1 // SWP_NOSIZE
	}
	if samePos && sameSize {
		return true
	}
	ok, _, _ := setPos.Call(hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), flags)
	return ok != 0
}
