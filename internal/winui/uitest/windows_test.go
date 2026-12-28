//go:build windows

package uitest

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user          = windows.NewLazySystemDLL("user32.dll")
	gdi           = windows.NewLazySystemDLL("gdi32.dll")
	createWindow  = user.NewProc("CreateWindowExW")
	destroyWindow = user.NewProc("DestroyWindow")
	getDC         = user.NewProc("GetDC")
	releaseDC     = user.NewProc("ReleaseDC")
	resources     = user.NewProc("GetGuiResources")
	createFont    = gdi.NewProc("CreateFontW")
	selectObject  = gdi.NewProc("SelectObject")
	deleteObject  = gdi.NewProc("DeleteObject")
	getFace       = gdi.NewProc("GetTextFaceW")
)

func handles(t *testing.T) (int, int) {
	t.Helper()
	g, _, _ := resources.Call(uintptr(windows.CurrentProcess()), 0)
	u, _, _ := resources.Call(uintptr(windows.CurrentProcess()), 1)
	if g == 0 || u == 0 {
		t.Fatal("GetGuiResources failed with active window")
	}
	return int(g), int(u)
}

// Windows CI may have only one monitor. The HWNDs and fonts are real,
// the logical DPI of each independent scene is supplied by the test.
func withWindow(t *testing.T, dpi int32, dark bool, draw func(dc uintptr)) {
	t.Helper()
	cls, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(cls)), 0, 0x80000000, 0, 0, 400, 300, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer destroyWindow.Call(hwnd)
	dc, _, _ := getDC.Call(hwnd)
	if dc == 0 {
		t.Fatal("GetDC")
	}
	defer releaseDC.Call(hwnd, dc)
	face, _ := windows.UTF16PtrFromString("Microsoft YaHei UI")
	weight := int32(400)
	if dark {
		weight = 700
	}
	font, _, _ := createFont.Call(uintptr(-(13*dpi+48)/96), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 6, 0, uintptr(unsafe.Pointer(face)))
	if font == 0 {
		t.Fatal("CreateFont")
	}
	defer deleteObject.Call(font)
	old, _, _ := selectObject.Call(dc, font)
	if old == 0 || old == ^uintptr(0) {
		t.Fatal("SelectObject")
	}
	defer selectObject.Call(dc, old)
	var buf [64]uint16
	getFace.Call(dc, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if err := CheckFont(windows.UTF16ToString(buf[:]), weight, 6); err != nil {
		t.Fatal(err)
	}
	draw(dc)
}

func TestWinUIWindows(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	withWindow(t, 96, false, func(first uintptr) {
		cycle := func() {
			for _, dpi := range []int32{96, 120, 144, 168, 192} {
				for _, dark := range []bool{false, true} {
					withWindow(t, dpi, dark, func(second uintptr) {
						if first == second {
							t.Fatal("shared window DC")
						}
					})
				}
			}
		}
		cycle()
		g, u := handles(t)
		for i := 0; i < 5; i++ {
			cycle()
		}
		gg, uu := handles(t)
		t.Logf("dual HWND 96-192 DPI: GDI %d->%d USER %d->%d", g, gg, u, uu)
		if gg > g || uu > u {
			t.Fatal("window resources grew after warm-up")
		}
	})
}

func TestCheckFont(t *testing.T) {
	for _, face := range []string{"SimSun", "NSimSun", "宋体", ""} {
		if CheckFont(face, 400, 6) == nil {
			t.Errorf("accepted %q", face)
		}
	}
	if CheckFont("Microsoft YaHei UI", 500, 6) == nil || CheckFont("Consolas", 700, 0) == nil {
		t.Fatal("invalid font parameters accepted")
	}
}
