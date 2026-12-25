package main

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

// userHandleCount returns the current process USER object count.
func userHandleCount() int {
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION, false, uint32(windows.GetCurrentProcessId()))
	if err != nil || proc == 0 {
		return 0
	}
	defer windows.CloseHandle(proc)
	n, _, _ := getGuiResources.Call(uintptr(proc), 1) // GR_USEROBJECTS
	return int(n)
}

// TestAppIconLoadSafeAndNoHandleLeak verifies loadAppIcons() is safe whether or
// not the test binary carries the compiled .syso resources, and that repeated
// calls do not leak USER or GDI handles (LR_SHARED returns shared handles).
func TestAppIconLoadSafeAndNoHandleLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance := wapi.GetModuleHandleW("")
	if instance == 0 {
		t.Fatal("GetModuleHandleW returned 0")
	}
	// Repeated calls must reuse the cached data-file module handle (sync.Once).
	if first := loadIconResourceModule(instance); first == 0 {
		t.Fatalf("loadIconResourceModule returned 0")
	}
	if got := loadIconResourceModule(instance); got != iconResModuleHandle {
		t.Fatalf("cached module handle mismatch: got=%#x cached=%#x", got, iconResModuleHandle)
	}
	// Warm up once before measuring; a missing resource (go test without .syso)
	// must silently yield 0,0 rather than panic.
	big, small := loadAppIcons(instance)
	t.Logf("loadAppIcons resources: big=%#x small=%#x", big, small)
	userBefore, gdiBefore := userHandleCount(), gdiHandleCount()
	for i := 0; i < 10; i++ {
		b, s := loadAppIcons(instance)
		if b != big || s != small {
			t.Fatalf("call %d returned inconsistent icons: big=%#x small=%#x want %#x/%#x", i, b, s, big, small)
		}
	}
	userAfter, gdiAfter := userHandleCount(), gdiHandleCount()
	if userAfter > userBefore {
		t.Fatalf("USER handle growth after 10 icon loads: before=%d after=%d", userBefore, userAfter)
	}
	if gdiAfter > gdiBefore {
		t.Fatalf("GDI handle growth after 10 icon loads: before=%d after=%d", gdiBefore, gdiAfter)
	}
	t.Logf("handles: USER %d->%d, GDI %d->%d", userBefore, userAfter, gdiBefore, gdiAfter)
}
