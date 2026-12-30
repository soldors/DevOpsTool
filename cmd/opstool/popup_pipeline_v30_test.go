package main

import "testing"

func TestPopupFirstFrameRendersBeforeShow(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	hwnd := uintptr(0x00C0FFEE)
	rendered := false
	ok := popupRenderOffscreen(hwnd, 120, 80, func(mem uintptr) {
		rendered = true
		d.painter.fillRect(mem, box(0, 0, 120, 80), rgb(0x16, 0x1B, 0x23))
	})
	if !ok || !rendered {
		t.Fatalf("offscreen frame not rendered: ok=%v rendered=%v", ok, rendered)
	}
	v, exists := popupBuffers.Load(hwnd)
	if !exists {
		t.Fatal("missing popup back buffer")
	}
	buf := v.(*popupBuffer)
	if buf.w != 120 || buf.h != 80 {
		t.Fatalf("DIB size=%dx%d", buf.w, buf.h)
	}
	for i, px := range popupPixels(buf) {
		if px>>24 != uint32(popupOpaqueSourceAlpha) {
			t.Fatalf("pixel %d alpha=%02X, want %02X", i, px>>24, popupOpaqueSourceAlpha)
		}
		if i == 0 && px&0xFFFFFF != 0x161B23 {
			t.Fatalf("first pixel=%06X", px&0xFFFFFF)
		}
	}
	popupShowFirstFrame(0, 0, 0, 0, 0, true, false) // no-op safety
	releaseAllPopupBuffers()
	if _, exists := popupBuffers.Load(hwnd); exists {
		t.Fatal("theme change did not release popup buffers")
	}
}

func TestDisableWindowTransitionsSafeWithoutDWM(t *testing.T) {
	disableWindowTransitions(0)
	disableWindowTransitions(0x00C0FFEE)
}
