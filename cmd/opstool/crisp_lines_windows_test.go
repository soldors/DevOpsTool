package main

import "testing"

func TestCrispLinesStayOnePixel(t *testing.T) {
	p := newNativePainter(96, newTheme(false))
	defer p.release()
	defer p.release()
	defer p.release()
	surface, pixels, ok := newIconBitmap(0, 64)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	bg := uint32(0xFFFFFF)
	ink := uint32(0x112233)
	p.fillRect(surface.dc, box(0, 0, 64, 64), bg)
	drawCrispHLine(p, surface.dc, 4, 10, 20, ink)
	for x := int32(4); x < 24; x++ {
		if got := pixels[10*64+x] & 0xFFFFFF; got != ink {
			t.Fatalf("h line x=%d got=%06X", x, got)
		}
		if got := pixels[9*64+x] & 0xFFFFFF; got != bg {
			t.Fatalf("h line halo above x=%d got=%06X", x, got)
		}
		if got := pixels[11*64+x] & 0xFFFFFF; got != bg {
			t.Fatalf("h line halo below x=%d got=%06X", x, got)
		}
	}
	drawCrispVLine(p, surface.dc, 30, 4, 20, ink)
	for y := int32(4); y < 24; y++ {
		if got := pixels[y*64+30] & 0xFFFFFF; got != ink {
			t.Fatalf("v line y=%d got=%06X", y, got)
		}
	}
	p.fillRect(surface.dc, box(0, 30, 64, 30), bg)
	drawCrispRectBorder(p, surface.dc, box(8, 34, 20, 20), ink)
	if got := pixels[34*64+8] & 0xFFFFFF; got != ink {
		t.Fatalf("border top=%06X", got)
	}
	if got := pixels[35*64+9] & 0xFFFFFF; got != bg {
		t.Fatalf("border interior=%06X", got)
	}
}
