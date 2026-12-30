package main

import (
	"runtime"
	"testing"
)

func TestTopBarControlsStayInsideCompactAndWideWindows(t *testing.T) {
	for _, dpi := range [...]int32{96, 120, 144, 192} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.paintHover = &d.windowHover
		for _, width := range [...]int32{760, 1000, 1700} {
			bar := box(0, 0, d.px(width), d.px(52))
			d.hits.reset()
			d.paintTopBar(0, layout{topBar: bar})
			if len(d.hits.regions) != len(moduleOrder)+6 {
				t.Fatalf("width %d DPI %d: %d controls, want %d", width, dpi, len(d.hits.regions), len(moduleOrder)+6)
			}
			for i, hit := range d.hits.regions {
				r := hit.rect
				if r.Left >= r.Right || r.Top >= r.Bottom || r.Left < bar.Left || r.Top < bar.Top || r.Right > bar.Right || r.Bottom > bar.Bottom {
					t.Errorf("width %d DPI %d: %s bounds %+v outside %+v", width, dpi, hit.label, r, bar)
				}
				for _, earlier := range d.hits.regions[:i] {
					q := earlier.rect
					if max(r.Left, q.Left) < min(r.Right, q.Right) && max(r.Top, q.Top) < min(r.Bottom, q.Bottom) {
						t.Errorf("width %d DPI %d: %s overlaps %s", width, dpi, hit.label, earlier.label)
					}
				}
			}
		}
	}
}

func TestTopBarFolderOutlineIsClosedAtEveryDPI(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen := acquireDC(0)
	if screen == 0 {
		t.Fatal("could not get a GDI device context")
	}
	defer procReleaseDC.Call(0, screen)
	getPixel := gdi32.NewProc("GetPixel")
	for _, dpi := range [...]int32{96, 120, 144, 192} {
		d := nativeWindow{dpi: dpi}
		p := newNativePainter(dpi, newTheme(false))
		defer p.release()
		defer p.release()
		var buffer paintBuffer
		edge := d.px(28)
		if !buffer.prepare(screen, edge, edge) {
			p.release()
			t.Fatal("could not allocate a GDI bitmap")
		}
		bounds := box(0, 0, edge, edge)
		glyph := centeredSquare(bounds, d.px(18))
		const ink = 0x000000
		p.fillRect(buffer.dc, bounds, 0xFFFFFF)
		paintModuleIcon(buffer.dc, p, glyph, moduleAssets, ink)
		grid := newIcon(p, glyph)
		for _, corner := range [...]iconPoint{{3, 6}, {3, 19}, {21, 8}, {21, 19}} {
			rgb, _, _ := getPixel.Call(buffer.dc, uintptr(grid.x(corner.x)), uintptr(grid.y(corner.y)))
			if rgb != ink {
				t.Errorf("DPI %d: folder outline missing corner %+v", dpi, corner)
			}
		}
		buffer.release()
		p.release()
	}
}
