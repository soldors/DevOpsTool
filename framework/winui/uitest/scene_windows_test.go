package uitest

import (
	"runtime"
	"slices"
	"testing"
	"unsafe"

	"github.com/soldors/winui/gfx"
)

// Fixed resource samples keep this scene independent of the business app,
// its current host, system counters and physical monitor configuration.
func drawScene(t *testing.T, target uintptr, dpi int32, dark bool) {
	t.Helper()
	px := func(v int32) int32 { return (v*dpi + 48) / 96 }
	w, h := px(144), px(80)
	theme := gfx.DefaultTheme(dark)
	s := gfx.NewDIB(target, w, h)
	if s == nil {
		t.Fatal("create scene")
	}
	defer s.Close()
	var raster gfx.Raster
	defer raster.Close()
	bg, ink := uint32(theme.CardSurface), uint32(theme.Accent)
	for i := range s.Pixels() {
		s.Pixels()[i] = bg
	}
	from, to := gfx.Point{X: px(4), Y: px(66)}, gfx.Point{X: px(138), Y: px(12)}
	raster.Line(s.DC(), from, to, theme.Accent, float32(dpi)*1.8/96)
	raster.Circle(s.DC(), to, px(3), theme.Accent, 0)
	full, edge := 0, 0
	for _, p := range s.Pixels() {
		switch p & 0xffffff {
		case bg:
		case ink:
			full++
		default:
			edge++
		}
	}
	if full == 0 || edge == 0 || s.Pixels()[to.Y*w+to.X]&0xffffff != ink {
		t.Fatalf("dpi=%d dark=%t solid=%d AA=%d", dpi, dark, full, edge)
	}
	// An inactive desktop can give a real HWND an empty visible region.
	// In that case test the blit into a second compatible surface and check
	// its contents, without ever displaying or activating the window.
	var clip gfx.Rect
	var dst *gfx.Surface
	if region, _, _ := gdi.NewProc("GetClipBox").Call(target, uintptr(unsafe.Pointer(&clip))); region == 1 {
		dst = gfx.NewDIB(target, w, h)
		if dst == nil {
			t.Fatal("create presentation surface")
		}
		defer dst.Close()
		target = dst.DC()
	}
	if !s.Present(target, gfx.Rect{Right: w, Bottom: h}) {
		t.Fatal("BitBlt")
	}
	gfx.Flush()
	if dst != nil && !slices.Equal(s.Pixels(), dst.Pixels()) {
		t.Fatal("incorrect presentation pixels")
	}
}

func TestWinUIDualWindowRaster(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	withWindow(t, 96, false, func(first uintptr) {
		a := gfx.NewDIB(first, 144, 80)
		if a == nil {
			t.Fatal("create first DIB")
		}
		defer a.Close()
		var raster gfx.Raster
		defer raster.Close()
		paint := func() {
			clear(a.Pixels())
			raster.Circle(a.DC(), gfx.Point{X: 32, Y: 32}, 16, gfx.DefaultTheme(false).Danger, 0)
		}
		paint()
		reference := slices.Clone(a.Pixels())
		if reference[32*144+32]&0xffffff != uint32(gfx.DefaultTheme(false).Danger) {
			t.Fatal("empty first window")
		}
		cycle := func() {
			for _, dpi := range []int32{96, 120, 144, 168, 192} {
				for _, dark := range []bool{false, true} {
					withWindow(t, dpi, dark, func(second uintptr) { drawScene(t, second, dpi, dark) })
					if !slices.Equal(reference, a.Pixels()) {
						t.Fatal("second window overwrote first")
					}
					paint()
					if !slices.Equal(reference, a.Pixels()) {
						t.Fatal("second window invalidated first raster")
					}
				}
			}
		}
		cycle()
		g, u := handles(t)
		for i := 0; i < 5; i++ {
			cycle()
		}
		gg, uu := handles(t)
		t.Logf("dual raster after warmup: GDI %d->%d USER %d->%d", g, gg, u, uu)
		if gg > g || uu > u {
			t.Fatal("leaked graphics resources")
		}
	})
}
