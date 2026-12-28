package uitest

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/soldors/winui/gfx"
)

// Exercise the actual public font and icon paths under two live HWNDs,
// including a DC which already has a different font selected.
func TestWinUIDualWindowResources(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	getObject := gdi.NewProc("GetObjectW")
	current := gdi.NewProc("GetCurrentObject")
	getInk := gdi.NewProc("GetTextColor")
	getMode := gdi.NewProc("GetBkMode")
	withWindow(t, 96, false, func(dc uintptr) {
		first := gfx.NewFontSet(96, gfx.QualityStandard)
		defer first.Close()
		mono := first.Font(gfx.FontMono)
		const sample = "A中文 123"
		w, h := mono.MeasureText(dc, sample)
		if w <= 0 || h <= 0 {
			t.Fatal("initial measurement")
		}
		cycle := func() {
			for _, dpi := range []int32{96, 120, 144, 168, 192} {
				for _, dark := range []bool{false, true} {
					withWindow(t, dpi, dark, func(other uintptr) {
						old, _, _ := current.Call(other, 6) // OBJ_FONT
						oldInk, _, _ := getInk.Call(other)
						oldMode, _, _ := getMode.Call(other)
						var icons gfx.IconCache
						defer icons.Close()
						var raster gfx.Raster
						defer raster.Close()
						theme := gfx.NewTheme(dark, gfx.Green)
						set := gfx.NewFontSet(dpi, gfx.QualitySharp)
						defer set.Close()
						for _, role := range []gfx.FontRole{gfx.FontBodyBold, gfx.FontTableMono, gfx.FontKeycap} {
							f := set.Font(role)
							if f.Primary == 0 || f.Primary == mono.Primary {
								t.Fatal("shared font handle")
							}
							var lf struct {
								height, width, escapement, orientation, weight                                     int32
								italic, underline, strikeOut, charSet, outPrecision, clipPrecision, quality, pitch byte
								face                                                                               [32]uint16
							}
							n, _, _ := getObject.Call(f.Primary, unsafe.Sizeof(lf), uintptr(unsafe.Pointer(&lf)))
							spec := gfx.RoleSpec(role)
							if n != unsafe.Sizeof(lf) || lf.height != -(spec.SizeTenths*dpi+480)/960 || lf.weight != spec.Weight || lf.quality != gfx.QualitySharp {
								t.Fatalf("%d DPI: wrong LOGFONT %+v", dpi, lf)
							}
							if err := CheckFont(gfx.ActualFace(f.Primary), lf.weight, lf.quality); err != nil {
								t.Fatal(err)
							}
							f.DrawText(other, gfx.Rect{Right: 100, Bottom: 40}, theme.Text, sample, gfx.AlignRight)
							f.DrawWrapped(other, gfx.Rect{Right: 70, Bottom: 80}, theme.Muted, sample)
						}
						edge := dpi / 6
						for glyph := gfx.GlyphPlus; glyph <= gfx.GlyphChevronDown; glyph++ {
							icons.Draw(other, gfx.Rect{Right: edge, Bottom: edge}, gfx.IconID(glyph), theme.Accent, func(target uintptr, box gfx.Rect, ink gfx.Color) { raster.Glyph(target, box, glyph, ink) })
						}
						if now, _, _ := current.Call(other, 6); old == 0 || old != now {
							t.Fatal("changed caller font")
						}
						if ink, _, _ := getInk.Call(other); ink != oldInk {
							t.Fatal("changed caller text color")
						}
						if mode, _, _ := getMode.Call(other); mode != oldMode {
							t.Fatal("changed caller background mode")
						}
					})
					if x, y := mono.MeasureText(dc, sample); x != w || y != h {
						t.Fatalf("first window metrics changed at %d DPI", dpi)
					}
				}
			}
		}
		cycle()
		g, u := handles(t)
		for range 3 {
			cycle()
		}
		gg, uu := handles(t)
		t.Logf("dual font/icon handles: GDI %d->%d USER %d->%d", g, gg, u, uu)
		if gg > g || uu > u {
			t.Fatal("leaked font or icon resources")
		}
	})
}
