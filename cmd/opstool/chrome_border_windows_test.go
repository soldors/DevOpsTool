package main

import (
	"fmt"
	"runtime"
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

func borderTestWindow(t *testing.T, dpi int32, dark bool) *nativeWindow {
	t.Helper()
	d := &nativeWindow{app: newWorkbenchState(), dpi: dpi}
	d.app.theme = newTheme(dark)
	d.painter = newNativePainter(dpi, d.app.theme)
	d.paintHover = &d.windowHover
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	return d
}

func TestV4OuterBorderActiveAndInactiveColors(t *testing.T) {
	for _, tc := range []struct {
		name         string
		dark, active bool
		color        uint32
	}{
		{"light-active", false, true, borderLightActive},
		{"light-inactive", false, false, borderLightInactive},
		{"dark-active", true, true, borderDarkActive},
		{"dark-inactive", true, false, borderDarkInactive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			d := borderTestWindow(t, 96, tc.dark)
			d.active = tc.active
			const width, height = 1100, 700
			surface, pixels, ok := newIconBitmap(0, width)
			if !ok {
				t.Fatal("create border bitmap")
			}
			defer surface.release()
			d.paintFrame(surface.dc, box(0, 0, width, height), false)
			flushIconGDI.Call()
			if got := pixels[height/2*width] & 0xffffff; got != tc.color {
				t.Fatalf("border=%06X, want %06X", got, tc.color)
			}
		})
	}
}

func TestV4OuterBorderIsOnePhysicalPixel(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		t.Run(fmt.Sprintf("%d", dpi), func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			d := borderTestWindow(t, dpi, false)
			d.active = true
			w, h := d.px(1100), d.px(700)
			surface, pixels, ok := newIconBitmap(0, w)
			if !ok {
				t.Fatal("create border bitmap")
			}
			defer surface.release()
			d.paintFrame(surface.dc, box(0, 0, w, h), false)
			flushIconGDI.Call()
			for i, points := range [][2]int32{
				{w / 2, w + w/2},
				{h / 2 * w, h/2*w + 1},
				{(h-1)*w + w/2, (h-2)*w + w/2},
				{h/2*w + w - 1, h/2*w + w - 2},
			} {
				edge, inner := pixels[points[0]]&0xffffff, pixels[points[1]]&0xffffff
				if edge != borderLightActive || inner == borderLightActive {
					t.Fatalf("edge %d: got outer=%06X inner=%06X", i, edge, inner)
				}
			}
		})
	}
}

func TestV4OuterBorderHiddenWhenMaximized(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := borderTestWindow(t, 96, false)
	d.active = true
	const width, height = 1100, 700
	surface, pixels, ok := newIconBitmap(0, width)
	if !ok {
		t.Fatal("create border bitmap")
	}
	defer surface.release()
	draw := func() uint32 {
		d.paintFrame(surface.dc, box(0, 0, width, height), false)
		flushIconGDI.Call()
		return pixels[width/2] & 0xffffff
	}
	d.maximized = true
	if got := draw(); got == borderLightActive || d.outerInset() != 0 {
		t.Fatalf("maximized border=%06X inset=%d", got, d.outerInset())
	}
	d.maximized = false
	if got := draw(); got != borderLightActive || d.outerInset() != 1 {
		t.Fatalf("restored border=%06X inset=%d", got, d.outerInset())
	}
}

func TestV4ResizeHitZonesAfterBorder(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d := borderTestWindow(t, dpi, false)
		w, h := d.px(1100), d.px(700)
		rect := box(0, 0, w, h)
		for _, c := range []struct {
			x, y int32
			want uintptr
		}{
			{1, h / 2, 10}, {w - 2, h / 2, 11},
			{w / 2, 1, 12}, {w / 2, h - 2, 15},
			{1, 1, 13}, {1, h - 2, 16}, {w - 2, h - 2, 17},
			// 关闭按钮覆盖右上角缩放热区：最右/最顶像素必须归关闭按钮。
			{w - 1, 0, hitClient}, {w - 2, 1, hitClient},
		} {
			if got := d.hitTestClient(rect, c.x, c.y); got != c.want {
				t.Fatalf("dpi=%d (%d,%d) hit=%d, want %d", dpi, c.x, c.y, got, c.want)
			}
		}
		d.maximized = true
		if got := d.hitTestClient(rect, 1, h/2); got != hitClient {
			t.Fatalf("maximized left edge hit=%d", got)
		}
	}
}

func TestV4OuterBorderNativeWindowMessages(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	d := borderTestWindow(t, 96, false)
	// Exercise the production window procedure on a hidden window.
	d.app.sessions = nil
	previous := nativeUI
	nativeUI = d
	t.Cleanup(func() {
		nativeUI = nil
		if d.hwnd != 0 {
			wapi.DestroyWindow(d.hwnd)
		}
		if d.instance != 0 {
			class, _ := windows.UTF16PtrFromString(nativeClass)
			user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(class)), d.instance)
			runtime.KeepAlive(class)
		}
		nativeUI = previous
	})
	if err := d.create(); err != nil {
		t.Fatal(err)
	}
	send := func(message uint32, value uintptr) { wapi.SendMessageW(d.hwnd, message, value, 0) }
	send(wapi.WM_ACTIVATE, 1)
	if !d.active {
		t.Fatal("WM_ACTIVATE did not set the border state")
	}
	send(wmNCActivate, 0)
	if d.active {
		t.Fatal("WM_NCACTIVATE did not clear the border state")
	}
	send(wmNCActivate, 1)
	send(wapi.WM_ACTIVATE, 0)
	if d.active {
		t.Fatal("WA_INACTIVE left the border active")
	}
	send(wapi.WM_SIZE, wapi.SIZE_MAXIMIZED)
	if d.outerInset() != 0 {
		t.Fatal("WM_SIZE maximize left the border visible")
	}
	send(wapi.WM_SIZE, wapi.SIZE_RESTORED)
	if d.outerInset() != 1 {
		t.Fatal("WM_SIZE restore did not restore the border")
	}

	if !dwmCompositionEnabled() {
		if d.updateWindowShadow() {
			t.Fatal("reported a DWM frame on a desktop without composition")
		}
		t.Log("DWM composition unavailable; pixel tests cover the fallback border")
		return
	}
	if !d.updateWindowShadow() {
		t.Fatal("DWM rejected the frame extension")
	}
	getAttribute := dwmapi.NewProc("DwmGetWindowAttribute")
	if err := getAttribute.Find(); err != nil {
		t.Fatal(err)
	}
	if !setDWMNonClientRendering(d.hwnd, false) {
		t.Fatal("could not simulate a compositor configuration change")
	}
	send(wmDWMCompositionChanged, 0)
	var enabled int32
	const dwmwaNCRenderingEnabled = 1
	status, _, _ := getAttribute.Call(d.hwnd, dwmwaNCRenderingEnabled, uintptr(unsafe.Pointer(&enabled)), unsafe.Sizeof(enabled))
	if status != 0 || enabled == 0 {
		t.Fatalf("composition change did not restore non-client rendering: HRESULT 0x%x, enabled=%d", status, enabled)
	}
	t.Log("DWM accepted the frame extension and reported non-client rendering enabled")
}
