package win32

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestP22Win32MonitorCollectionAndPlacementPrimitives(t *testing.T) {
	// Show and destroy each HWND on the thread that created it. No other
	// thread pumps messages for these standalone test windows.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	EnableDPI() // match host register() DPI context in isolated desktop; never change real monitor settings

	mons := CollectMonitors()
	if len(mons) == 0 {
		t.Fatal("CollectMonitors returned empty on isolated desktop")
	}
	primaryCount := 0
	for i, m := range mons {
		if m.Monitor.Right <= m.Monitor.Left || m.Monitor.Bottom <= m.Monitor.Top {
			t.Fatalf("monitor %d invalid Bounds: %+v", i, m.Monitor)
		}
		if m.WorkArea.Right <= m.WorkArea.Left || m.WorkArea.Bottom <= m.WorkArea.Top {
			t.Fatalf("monitor %d invalid WorkArea: %+v", i, m.WorkArea)
		}
		if m.DPI <= 0 {
			t.Fatalf("monitor %d invalid DPI %d", i, m.DPI)
		}
		if m.Primary {
			primaryCount++
		}
	}
	if primaryCount != 1 {
		t.Fatalf("expected exactly 1 primary monitor, got %d (%+v)", primaryCount, mons)
	}

	// Create normal top-level (ex=0) and tool window (ex=WS_EX_TOOLWINDOW) via STATIC class.
	createWin := user.NewProc("CreateWindowExW")
	cls, _ := windows.UTF16PtrFromString("STATIC")
	normalHwnd, _, _ := createWin.Call(0, uintptr(unsafe.Pointer(cls)), 0, uintptr(0x80000000), 100, 80, 500, 360, 0, 0, 0, 0)
	if normalHwnd == 0 {
		t.Fatal("failed creating normal test HWND")
	}
	defer Destroy(normalHwnd)
	toolHwnd, _, _ := createWin.Call(0x80, uintptr(unsafe.Pointer(cls)), 0, uintptr(0x80000000), 160, 120, 500, 360, 0, 0, 0, 0)
	if toolHwnd == 0 {
		t.Fatal("failed creating tool test HWND")
	}
	defer Destroy(toolHwnd)

	if IsToolWindow(normalHwnd) {
		t.Fatal("normal top-level window reported IsToolWindow=true")
	}
	if !IsToolWindow(toolHwnd) {
		t.Fatal("WS_EX_TOOLWINDOW reported IsToolWindow=false")
	}
	if IsToolWindow(0) {
		t.Fatal("zero hwnd IsToolWindow=true")
	}

	wi, ok := MonitorInfoForWindow(normalHwnd)
	if !ok || wi.WorkArea != mons[0].WorkArea && len(mons) == 1 {
		t.Fatalf("MonitorInfoForWindow failed: %+v ok=%v", wi, ok)
	}
	b := Bounds(normalHwnd)
	ri, okR := MonitorInfoForRect(b)
	if !okR || ri.Monitor != wi.Monitor {
		t.Fatalf("MonitorInfoForRect mismatch: %+v vs %+v", ri, wi)
	}

	// MoveResizeWindowNoActivate applies exact rect and keeps focus/z-order.
	Show(normalHwnd, 5)
	target := Rect{Left: 120, Top: 110, Right: 620, Bottom: 470}
	if !MoveResizeWindowNoActivate(normalHwnd, target) {
		t.Fatal("MoveResizeWindowNoActivate failed")
	}
	if got := Bounds(normalHwnd); got != target {
		t.Fatalf("Bounds after MoveResizeWindowNoActivate = %+v want %+v", got, target)
	}
	// Identical rect again is a no-op returning true; invalid rect rejected.
	if !MoveResizeWindowNoActivate(normalHwnd, target) {
		t.Fatal("no-op MoveResizeWindowNoActivate returned false")
	}
	if MoveResizeWindowNoActivate(normalHwnd, Rect{Left: 10, Top: 10, Right: 5, Bottom: 20}) {
		t.Fatal("inverted rect accepted by MoveResizeWindowNoActivate")
	}

	// Process DPI awareness must NOT be changed by monitor collection.
	readProcessDPIAwareness := func() int32 {
		shcore := windows.NewLazySystemDLL("shcore.dll")
		p := shcore.NewProc("GetProcessDpiAwareness")
		if p.Find() != nil {
			return -1
		}
		var level int32
		hProc, _ := windows.GetCurrentProcess()
		hr, _, _ := p.Call(uintptr(hProc), uintptr(unsafe.Pointer(&level)))
		if hr != 0 {
			return -1
		}
		return level
	}
	awareBefore := readProcessDPIAwareness()
	_ = CollectMonitors()
	if awareAfter := readProcessDPIAwareness(); awareAfter != awareBefore {
		t.Fatalf("CollectMonitors changed process DPI awareness: %d -> %d", awareBefore, awareAfter)
	}

	// Missing API degradation: simulate missing EnumDisplayMonitors -> single-monitor fallback works.
	savedEnum := enumMonitorsProc
	enumMonitorsProc = user.NewProc("EnumDisplayMonitors_P22_Missing_Test")
	defer func() { enumMonitorsProc = savedEnum }()
	fallbackMons := CollectMonitors()
	enumMonitorsProc = savedEnum
	if len(fallbackMons) != 1 || fallbackMons[0].WorkArea.Right <= fallbackMons[0].WorkArea.Left {
		t.Fatalf("fallback CollectMonitors failed: %+v", fallbackMons)
	}

	// Missing MonitorFromRect export -> MonitorInfoForRect returns ok=false cleanly.
	savedMonRect := monitorFromRectProc
	monitorFromRectProc = user.NewProc("MonitorFromRect_P22_Missing_Test")
	_, okMiss := MonitorInfoForRect(b)
	monitorFromRectProc = savedMonRect
	if okMiss {
		t.Fatal("MonitorInfoForRect must return ok=false when MonitorFromRect missing")
	}

	// Missing GetDpiForMonitor export -> monitorEffectiveDPI falls back safely (>0).
	savedDpiMon := monitorDPI
	monitorDPI = windows.NewLazySystemDLL("shcore.dll").NewProc("GetDpiForMonitor_P22_Missing_Test")
	fallbackDPI := monitorEffectiveDPI(0)
	monitorDPI = savedDpiMon
	if fallbackDPI <= 0 {
		t.Fatalf("monitorEffectiveDPI fallback = %d, want > 0", fallbackDPI)
	}

	// CollectMonitors restores full list after simulated missing export restored.
	if again := CollectMonitors(); len(again) != len(mons) {
		t.Fatalf("monitor list changed after restoring LazyProc: %d vs %d", len(again), len(mons))
	}
	t.Logf("monitors=%d monitorDPI=%d processDPIAwarenessBeforeAfter=%d fallbackDPI=%d", len(mons), mons[0].DPI, awareBefore, fallbackDPI)
}
