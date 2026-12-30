package main

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestIconSmoothingBlendsEdgesAndReusesBitmap(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen := acquireDC(0)
	if screen == 0 {
		t.Fatal("could not get a GDI device context")
	}
	defer procReleaseDC.Call(0, screen)

	p := newNativePainter(120, newTheme(false))
	defer p.release()
	defer p.release()
	defer func() { p.release() }()
	const edge = 24
	var target paintBuffer
	if !target.prepare(screen, edge, edge) {
		t.Fatal("could not allocate the icon destination")
	}
	defer target.release()
	r := box(0, 0, edge, edge)
	p.fillRect(target.dc, r, 0xffffff)
	drawSearchGlyph(target.dc, p, r, 0)
	bitmap := p.iconBitmaps.Bitmap(shapeSearch, edge, 0)
	if bitmap == 0 {
		t.Fatal("missing rasterized icon")
	}
	drawSearchGlyph(target.dc, p, r, 0)
	if p.iconBitmaps.Len() != 1 || p.iconBitmaps.Bitmap(shapeSearch, edge, 0) != bitmap {
		t.Fatal("repeat drawing replaced the cached bitmap")
	}

	getPixel := gdi32.NewProc("GetPixel")
	partial := 0
	for y := range edge {
		for x := range edge {
			color, _, _ := getPixel.Call(target.dc, uintptr(x), uintptr(y))
			if color > 0 && color < 0xffffff {
				partial++
			}
		}
	}
	if partial == 0 {
		t.Fatal("icon edges contain no partially covered pixels")
	}
	p.rebuildFonts(144)
	if p.iconBitmaps.Len() != 0 {
		t.Fatal("DPI change retained old icon bitmaps")
	}
}

func TestNativeFontRequestsClearType(t *testing.T) {
	font := makeFaceFont("Segoe UI", 13, 400, 96)
	if font == 0 {
		t.Fatal("could not create a native font")
	}
	defer procDeleteObject.Call(font)
	var spec logFontW
	getObject := gdi32.NewProc("GetObjectW")
	n, _, _ := getObject.Call(font, unsafe.Sizeof(spec), uintptr(unsafe.Pointer(&spec)))
	if n != unsafe.Sizeof(spec) || (spec.quality != 4 && spec.quality != 5 && spec.quality != 6) || spec.quality != defaultFontQuality {
		t.Fatalf("font metadata bytes=%d quality=%d, want default natural ClearType (%d)", n, spec.quality, defaultFontQuality)
	}
}

func TestP2IconModuleAndDrawerKeys(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := newNativePainter(96, newTheme(false))
	defer p.release()
	defer p.release()
	defer p.release()
	surface := testOffscreenSurface(t, 64)
	r := box(0, 0, 24, 24)
	ink := p.col().Accent
	drawModuleGlyph(surface.dc, p, r, moduleHome, ink)
	iconArrowUp(surface.dc, p, r, ink)
	if p.iconBitmaps.Len() != 2 {
		t.Fatal("home and up icons incorrectly shared a bitmap")
	}
	for _, m := range moduleOrder {
		if shapeModuleBase+iconShape(m) >= shapeDrawerBase {
			t.Fatalf("module %d overlaps drawer icon IDs", m)
		}
	}
	// The menu, navigation and body have identical native face parameters.
	if p.menu != p.body || p.nav != p.body {
		t.Fatal("duplicate body HFONTs")
	}
}
