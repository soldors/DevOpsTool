package gfx

import (
	"math"
	"runtime"
	"slices"
	"testing"

	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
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

func TestRasterLineMaskReuse(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const side = 320
	dst := NewDIB(0, side, side)
	if dst == nil {
		t.Fatal("DIB")
	}
	defer dst.Close()
	var r Raster
	defer r.Close()
	ink := DefaultTheme(false).Accent
	from := Point{X: 6, Y: 6}
	line := func(span int32) {
		r.Line(dst.DC(), from, Point{X: from.X + span, Y: from.Y + span}, ink, 1.5)
	}
	// With two pixels of padding on each side these masks are 128² and 129².
	line(123)
	if len(r.masks) != 1 || r.tempMask != nil {
		t.Fatal("16 KiB mask should stay in the shape cache")
	}
	line(124)
	if len(r.masks) != 1 || len(r.tempMask) != 129*129 {
		t.Fatalf("above cache limit: cached=%d temporary=%d", len(r.masks), len(r.tempMask))
	}
	Flush()
	clear(dst.Pixels())
	line(300)
	Flush()
	want := slices.Clone(dst.Pixels())
	if alphaRGB(want[156*side+156]) != uint32(ink) || want[156*side+6] != 0 {
		t.Fatal("unexpected diagonal coverage")
	}
	buf := &r.tempMask[0]
	// Reuse the same storage for a different shape before reversing the line.
	r.Circle(dst.DC(), Point{X: 156, Y: 156}, 100, ink, 0)
	Flush()
	clear(dst.Pixels())
	r.Line(dst.DC(), Point{X: 306, Y: 306}, from, ink, 1.5)
	Flush()
	if !slices.Equal(dst.Pixels(), want) || &r.tempMask[0] != buf {
		t.Fatal("reused mask changed line pixels or allocated a new buffer")
	}
	// Compare against the cached path to exclude platform-specific AlphaBlend costs.
	cached := testing.AllocsPerRun(20, func() { line(123) })
	large := testing.AllocsPerRun(20, func() { line(300) })
	if large > cached {
		t.Fatalf("allocations per line: large=%v cached=%v", large, cached)
	}
	line(1020) // 1025² bytes exceeds the per-raster reuse budget.
	if len(r.masks) != 1 || &r.tempMask[0] != buf || cap(r.tempMask) > maxReusableMask {
		t.Fatal("oversized line retained its mask")
	}
}

func BenchmarkRasterLine(b *testing.B) {
	for _, tc := range []struct {
		name   string
		dx, dy int32
	}{
		{"cached", 123, 123},
		{"300x300", 300, 300},
		{"800x600", 800, 600},
		{"1600x900", 1600, 900},
	} {
		b.Run(tc.name, func(b *testing.B) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			dst := NewDIB(0, tc.dx+16, tc.dy+16)
			if dst == nil {
				b.Fatal("DIB")
			}
			defer dst.Close()
			var r Raster
			defer r.Close()
			ink := DefaultTheme(false).Accent
			from, to := Point{X: 6, Y: 6}, Point{X: tc.dx + 6, Y: tc.dy + 6}
			r.Line(dst.DC(), from, to, ink, 1.5)
			b.ReportAllocs()
			for b.Loop() {
				r.Line(dst.DC(), from, to, ink, 1.5)
			}
		})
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

func alphaRGB(p uint32) uint32 { return p & 0xffffff }

func TestRasterFillAlphaAndRoundedAlpha(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const width, height = 64, 48
	dst := NewDIB(0, width, height)
	if dst == nil {
		t.Fatal("alpha DIB")
	}
	defer dst.Close()
	var r Raster
	defer r.Close()
	bg, fg := Color(0x203040), Color(0x336699)
	full := Rect{Right: width, Bottom: height}
	reset := func() {
		win32.Fill(dst.DC(), full, bg.ColorRef())
		Flush()
	}
	const blended = uint32(0x2a4b6d) // exact 0x336699 over 0x203040 at alpha 128

	reset()
	r.FillAlpha(dst.DC(), Rect{Left: 5, Top: 5, Right: 20, Bottom: 20}, fg, 0)
	Flush()
	if got := alphaRGB(dst.Pixels()[10*width+10]); got != alphaRGB(uint32(bg)) {
		t.Fatalf("alpha 0 changed destination: %06x", got)
	}
	r.FillAlpha(dst.DC(), Rect{Left: 5, Top: 5, Right: 20, Bottom: 20}, fg, 255)
	Flush()
	if got := alphaRGB(dst.Pixels()[10*width+10]); got != alphaRGB(uint32(fg)) {
		t.Fatalf("alpha 255 not opaque: %06x", got)
	}

	reset()
	r.FillAlpha(dst.DC(), Rect{Left: 5, Top: 5, Right: 20, Bottom: 20}, fg, 128)
	Flush()
	if got := alphaRGB(dst.Pixels()[10*width+10]); got != blended {
		t.Fatalf("FillAlpha center = %06x, want %06x", got, blended)
	}
	if got := alphaRGB(dst.Pixels()[4*width+4]); got != alphaRGB(uint32(bg)) {
		t.Fatalf("FillAlpha outside changed: %06x", got)
	}

	rr := Rect{Left: 8, Top: 6, Right: 50, Bottom: 38}
	const radius = int32(7)
	reset()
	r.RoundedAlpha(dst.DC(), rr, radius, fg, 128)
	Flush()
	inside, outside := 0, 0
	for y := rr.Top; y < rr.Bottom; y++ {
		for x := rr.Left; x < rr.Right; x++ {
			cov := Coverage(RoundedRectDistance(rr, float64(x)+0.5, float64(y)+0.5, radius))
			got := alphaRGB(dst.Pixels()[int(y)*width+int(x)])
			switch cov {
			case 255:
				inside++
				if got != blended {
					t.Fatalf("interior (%d,%d) = %06x, want uniform %06x (seam)", x, y, got, blended)
				}
			case 0:
				outside++
				if got != alphaRGB(uint32(bg)) {
					t.Fatalf("outside corner (%d,%d) = %06x, want background %06x", x, y, got, alphaRGB(uint32(bg)))
				}
			}
		}
	}
	if inside == 0 || outside == 0 {
		t.Fatalf("unexpected coverage split: inside=%d outside=%d", inside, outside)
	}
	// The four corners and all three internal strips are separate nonoverlap
	// regions; these pixels touch those seams and must stay the same RGB.
	for _, p := range []Point{{X: 15, Y: 12}, {X: 15, Y: 13}, {X: 14, Y: 13}, {X: 20, Y: 13}, {X: 20, Y: 30}, {X: 14, Y: 30}} {
		if got := alphaRGB(dst.Pixels()[int(p.Y)*width+int(p.X)]); got != blended {
			t.Fatalf("seam pixel %+v = %06x, want %06x", p, got, blended)
		}
	}

	draw := func() {
		r.RoundedAlpha(dst.DC(), rr, radius, fg, 128)
		r.FillAlpha(dst.DC(), Rect{Left: 22, Top: 20, Right: 42, Bottom: 30}, fg, 64)
		Flush()
	}
	get := windows.NewLazySystemDLL("user32.dll").NewProc("GetGuiResources")
	draw()
	before, _, _ := get.Call(^uintptr(0), 0)
	for range 30 {
		draw()
	}
	after, _, _ := get.Call(^uintptr(0), 0)
	t.Logf("30 alpha repaints: GDI %d -> %d", before, after)
	if before == 0 || after == 0 || after > before {
		t.Fatalf("GDI handle growth after warmup: %d -> %d", before, after)
	}
}
