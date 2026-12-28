package gfx

import (
	"math"
	"runtime"
	"testing"
)

func TestColorOrderAndThemeValue(t *testing.T) {
	c := RGB(0x19, 0x75, 0xe2)
	if c != 0x1975e2 || c.ColorRef() != 0xe27519 || c.ColorRef().RGB() != c {
		t.Fatalf("wrong COLORREF order: %x", c.ColorRef())
	}
	a, b := DefaultTheme(false), DefaultTheme(true)
	a.Accent = b.Accent
	if DefaultTheme(false).Accent == a.Accent || b.Accent != 0x7c78f8 {
		t.Fatal("mutable theme default")
	}
	if Mix(0, 0xffffff, 0.5) != 0x7f7f7f {
		t.Fatal("changed RGB rounding")
	}
}

func TestRasterCompositeStrideAndLifetime(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dst := NewDIB(0, 24, 16)
	if dst == nil {
		t.Fatal("DIB")
	}
	defer dst.Close()
	var r Raster
	defer r.Close()
	// Prime a wider, taller scratch buffer, then force non-square patches.
	r.Composite(dst.DC(), Point{}, make([]byte, 18*12), 18, 12, 0, 0)
	if r.scratch == nil {
		t.Fatal("no scratch DIB")
	}
	old := r.scratch
	r.Composite(dst.DC(), Point{X: 3, Y: 1}, []byte{255, 0, 0, 255, 255, 0}, 2, 3, 0xff0000, 0x0000ff)
	if r.scratch != old {
		t.Fatal("lost capacity")
	}
	pix := dst.Pixels()
	for i, want := range map[int]uint32{27: 0xff0000, 28: 0, 51: 0, 52: 0x7f007f, 75: 0x0000ff, 76: 0} {
		if got := pix[i] & 0xffffff; got != want {
			t.Fatalf("pixel %d: got %06x want %06x", i, got, want)
		}
	}
	r.FillArea(dst.DC(), Rect{Left: 0, Top: 6, Right: 2, Bottom: 10}, 0x00ff00, 1, []float32{0, -1})
	if pix[6*24]&0xffffff != 0x00ff00 || pix[9*24]&0xffffff != 0 || pix[6*24+1]&0xffffff != 0 {
		t.Fatal("area gradient or gap mismatch")
	}
	r.Close()
	if old.DC() != 0 || old.Pixels() != nil {
		t.Fatal("retained scratch")
	}
	r.Close()
	dst.Close()
	dst.Close()
	if dst.DC() != 0 || dst.Bitmap() != 0 || dst.Pixels() != nil {
		t.Fatal("retained released surface")
	}
}

func TestRasterRejectsInvalidSizes(t *testing.T) {
	for _, pair := range [][2]int32{{0, 9}, {3, -1}, {65536, 65536}, {math.MaxInt32, math.MaxInt32}} {
		if b := NewDIB(0, pair[0], pair[1]); b != nil {
			b.Close()
			t.Fatalf("invalid DIB %v", pair)
		}
	}
	var r Raster
	defer r.Close()
	// A bad mask length must not wrap to zero on 386.
	r.Composite(1, Point{}, nil, 65536, 65536, 0, 0)
	r.Line(1, Point{X: math.MinInt32}, Point{X: math.MaxInt32}, 0, 1)
	r.Circle(1, Point{}, math.MaxInt32, 0, 0)
	if r.scratch != nil || len(r.masks) > 0 {
		t.Fatal("invalid dimensions reached allocation")
	}
}

func TestSDFCoverage(t *testing.T) {
	if Coverage(-1) != 255 || Coverage(0) != 128 || Coverage(1) != 0 {
		t.Fatal("coverage")
	}
	box := Rect{Right: 30, Bottom: 20}
	if RoundedRectDistance(box, 0, 0, 4) <= 0 || RoundedRectDistance(box, 15, 10, 4) >= 0 {
		t.Fatal("rounded rect")
	}
}
