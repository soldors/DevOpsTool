package main

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestBufferedPaintRespectsDirtyBoundsAndClipping(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		t.Fatal("could not get a GDI device context")
	}
	defer procReleaseDC.Call(0, screen)

	var target, buffer paintBuffer
	defer target.release()
	defer buffer.release()
	if !target.prepare(screen, 5, 5) || !buffer.prepare(screen, 5, 5) {
		t.Fatal("could not allocate compatible bitmaps")
	}
	bitmap := buffer.bitmap
	if !buffer.prepare(screen, 4, 4) || buffer.bitmap != bitmap {
		t.Fatal("resizing within capacity reallocated the frame")
	}

	setPixel := gdi32.NewProc("SetPixel")
	getPixel := gdi32.NewProc("GetPixel")
	const white, black = 0xFFFFFF, 0
	for _, x := range []uintptr{0, 2, 3} {
		setPixel.Call(target.dc, x, 2, white)
		setPixel.Call(buffer.dc, x, 2, black)
	}
	dirty := wapi.RECT{Left: 1, Top: 1, Right: 4, Bottom: 4}
	gdiIntersectClipRect.Call(target.dc, 0, 0, 3, 5)
	if !buffer.present(target.dc, dirty) {
		t.Fatal("BitBlt failed")
	}
	gdiSelectClipRgn := gdi32.NewProc("SelectClipRgn")
	gdiSelectClipRgn.Call(target.dc, 0)
	for _, sample := range []struct{ x, color uintptr }{{0, white}, {2, black}, {3, white}} {
		pixel, _, _ := getPixel.Call(target.dc, sample.x, 2)
		if pixel != sample.color {
			t.Fatalf("pixel %d = %#x, want %#x", sample.x, pixel, sample.color)
		}
	}
}

func TestHoverOnlyInvalidatesChangedRegions(t *testing.T) {
	row := wapi.RECT{Left: 10, Top: 10, Right: 100, Bottom: 30}
	button := wapi.RECT{Left: 70, Top: 12, Right: 95, Bottom: 28}
	h := hoverState{regions: []wapi.RECT{row, button}}
	if dirty, changed := h.update(12, 12, true); !changed || dirty != row {
		t.Fatalf("enter row invalidation: %+v, %t", dirty, changed)
	}
	if _, changed := h.update(22, 17, true); changed {
		t.Fatal("motion within the same row invalidated")
	}
	if dirty, changed := h.update(72, 17, true); !changed || dirty != button {
		t.Fatalf("moving onto nested button invalidation: %+v, %t", dirty, changed)
	}
	if dirty, changed := h.update(0, 0, false); !changed || dirty != row {
		t.Fatalf("leaving window invalidation: %+v, %t", dirty, changed)
	}
	if _, changed := h.update(2, 2, true); changed {
		t.Fatal("entering empty space invalidated")
	}
}
