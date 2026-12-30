package gfx

import (
	"math"
	"reflect"
	"runtime"
	"testing"

	"github.com/soldors/winui/internal/win32"
)

func TestP14RasterScratchBudgetAndShrink(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dst := NewDIB(0, 256, 256)
	if dst == nil {
		t.Fatal("DIB")
	}
	defer dst.Close()
	area := func(r *Raster, w, h int32) {
		r.FillArea(dst.DC(), Rect{Right: w, Bottom: h}, Color(0x336699), 0.2, make([]float32, w))
		if r.scratch == nil {
			t.Fatalf("FillArea %dx%d did not size scratch", w, h)
		}
	}
	check := func(r *Raster, w, h int32) {
		if r.scratch == nil || r.scratch.Width() != w || r.scratch.Height() != h {
			t.Fatalf("scratch=%dx%d want %dx%d", r.scratch.Width(), r.scratch.Height(), w, h)
		}
	}
	logScratch := func(tag string, r *Raster) {
		t.Logf("%s scratch=%dx%d bytes=%d", tag, r.scratch.Width(), r.scratch.Height(), p14ScratchPixels(r.scratch)*4)
	}
	var r Raster
	defer r.Close()
	area(&r, 1600, 300)
	check(&r, 1600, 300)
	logScratch("g1 1600x300", &r)
	first := r.scratch
	area(&r, 1600, 300)
	if r.scratch != first {
		t.Fatal("same hot footprint reallocated")
	}
	area(&r, 300, 900)
	check(&r, 300, 900)
	logScratch("g1 300x900", &r)
	if p14ScratchPixels(r.scratch) >= 1600*900 {
		t.Fatal("unrelated width/height merged into a full rectangle")
	}
	area(&r, 16, 16)
	check(&r, 300, 900)
	logScratch("g1 16x16", &r)
	for i := 1; i < scratchShrinkAfter; i++ {
		area(&r, 16, 16)
	}
	check(&r, 16, 16)
	t.Logf("group1 final scratch=%dx%d", r.scratch.Width(), r.scratch.Height())

	var r2 Raster
	defer r2.Close()
	area(&r2, 3840, 100)
	check(&r2, 3840, 100)
	logScratch("g2 3840x100", &r2)
	area(&r2, 100, 2160)
	check(&r2, 100, 2160)
	logScratch("g2 100x2160", &r2)
	if got := p14ScratchPixels(r2.scratch); got == 3840*2160 {
		t.Fatalf("group2 merged to 33MB: %d", got)
	}
	area(&r2, 16, 16)
	check(&r2, 100, 2160)
	logScratch("g2 16x16", &r2)
	for i := 1; i < scratchShrinkAfter; i++ {
		area(&r2, 16, 16)
	}
	check(&r2, 16, 16)
	t.Logf("group2 final scratch=%dx%d", r2.scratch.Width(), r2.scratch.Height())
}

func p14ScratchPixels(s *Surface) int {
	if s == nil {
		return 0
	}
	return int(s.Width()) * int(s.Height())
}

func TestP14RasterBudgetGuard(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dst := NewDIB(0, 32, 32)
	if dst == nil {
		t.Fatal("DIB")
	}
	defer dst.Close()
	var r Raster
	defer r.Close()
	if r.ensure(dst.DC(), 4097, 4096) {
		t.Fatal("ensure accepted 16,781,312 pixels above maxMask")
	}
	if r.scratch != nil {
		t.Fatal("rejected request allocated scratch")
	}
	if r.ensure(dst.DC(), math.MaxInt32, math.MaxInt32) {
		t.Fatal("wide-integer guard overflowed")
	}
	r.budget = 64
	if r.ensure(dst.DC(), 9, 8) {
		t.Fatal("small-budget 9x8 accepted")
	}
	if !r.ensure(dst.DC(), 8, 8) {
		t.Fatal("small-budget 8x8 rejected")
	}
	if r.scratch.Width() != 8 || r.scratch.Height() != 8 {
		t.Fatalf("small-budget scratch=%dx%d", r.scratch.Width(), r.scratch.Height())
	}
}

func p14DrawComposite(budget int64) []uint32 {
	dst := NewDIB(0, 19, 12)
	if dst == nil {
		panic("DIB")
	}
	defer dst.Close()
	win32.Fill(dst.DC(), Rect{Right: 19, Bottom: 12}, Color(0x203040).ColorRef())
	Flush()
	var r Raster
	defer r.Close()
	r.budget = budget
	mask := make([]byte, 17*11)
	for i := range mask {
		mask[i] = byte((i*53 + 17) & 255)
	}
	r.Composite(dst.DC(), Point{X: 2, Y: 1}, mask, 17, 11, 0x123456, 0xabcdef)
	Flush()
	return append([]uint32(nil), dst.Pixels()...)
}

func p14DrawFillArea(budget int64) []uint32 {
	dst := NewDIB(0, 24, 16)
	if dst == nil {
		panic("DIB")
	}
	defer dst.Close()
	win32.Fill(dst.DC(), Rect{Right: 24, Bottom: 16}, Color(0x203040).ColorRef())
	Flush()
	var r Raster
	defer r.Close()
	r.budget = budget
	tops := make([]float32, 19)
	for i := range tops {
		tops[i] = float32((i*37)%13) - 3.5
	}
	r.FillArea(dst.DC(), Rect{Left: 1, Top: 2, Right: 20, Bottom: 15}, 0x336699, 0.73, tops)
	Flush()
	return append([]uint32(nil), dst.Pixels()...)
}

func TestP14RasterChunkFidelity(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	full := p14DrawComposite(0)
	for _, budget := range []int64{1, 7, 16, 64} {
		if got := p14DrawComposite(budget); !reflect.DeepEqual(got, full) {
			t.Fatalf("Composite budget %d differs at boundaries", budget)
		}
	}
	fullArea := p14DrawFillArea(0)
	for _, budget := range []int64{1, 5, 17, 64} {
		if got := p14DrawFillArea(budget); !reflect.DeepEqual(got, fullArea) {
			t.Fatalf("FillArea budget %d differs at boundaries", budget)
		}
	}
}

func TestP14RasterWithMaskReuseAndNesting(t *testing.T) {
	var r Raster
	defer r.Close()
	var ptr uintptr
	for call := 0; call < 3; call++ {
		if !r.WithMask(16, 16, func(mask []byte) {
			if len(mask) != 256 {
				t.Fatalf("mask len=%d", len(mask))
			}
			for _, v := range mask {
				if v != 0 {
					t.Fatal("reused mask not cleared before callback")
				}
			}
			if call == 0 {
				ptr = reflect.ValueOf(mask).Pointer()
			} else if reflect.ValueOf(mask).Pointer() != ptr {
				t.Fatal("mask slice not reused")
			}
			mask[0] = byte(call + 1)
		}) {
			t.Fatal("WithMask rejected 16x16")
		}
	}
	var outer, inner uintptr
	r.WithMask(8, 8, func(mask []byte) {
		outer = reflect.ValueOf(mask).Pointer()
		mask[0], mask[63] = 7, 6
		r.WithMask(4, 4, func(innerMask []byte) {
			inner = reflect.ValueOf(innerMask).Pointer()
			if innerMask[0] != 0 {
				t.Fatal("nested mask was not fresh")
			}
			innerMask[0] = 9
		})
		if mask[0] != 7 || mask[63] != 6 {
			t.Fatal("nested WithMask aliased outer buffer")
		}
	})
	if outer == inner {
		t.Fatal("nested mask shares the outer slice")
	}
	r.WithMask(2048, 1024, func(mask []byte) { mask[0] = 1 })
	if len(r.tempMask) > maxReusableMask || cap(r.tempMask) > maxReusableMask {
		t.Fatalf("reusable mask grew beyond cap: %d", cap(r.tempMask))
	}
	if r.WithMask(0, 2, func([]byte) {}) || r.WithMask(2, 2, nil) {
		t.Fatal("invalid WithMask accepted")
	}
}

func BenchmarkP14RasterComposite(b *testing.B) {
	b.ReportAllocs()
	b.StopTimer()
	dst := NewDIB(0, 640, 360)
	if dst == nil {
		b.Fatal("DIB")
	}
	defer dst.Close()
	var r Raster
	defer r.Close()
	mask := make([]byte, 640*360)
	for i := range mask {
		mask[i] = byte(i)
	}
	r.Composite(dst.DC(), Point{}, mask, 640, 360, 0, 0xffffff)
	b.StartTimer()
	for i := 0; i < b.N; i++ {
		r.Composite(dst.DC(), Point{}, mask, 640, 360, 0, 0xffffff)
	}
}

func TestP14RasterMixedPatches(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dst := NewDIB(0, 64, 64)
	if dst == nil {
		t.Fatal("DIB")
	}
	defer dst.Close()
	var r Raster
	defer r.Close()
	// Small panels draw many strips and corners; avoid rebuilding each pass.
	if !r.ensure(dst.DC(), 64, 64) {
		t.Fatal("initial scratch")
	}
	if !r.ensure(dst.DC(), 100, 10) || !r.ensure(dst.DC(), 10, 100) {
		t.Fatal("alternating strips")
	}
	first := r.scratch
	for range 3 {
		if !r.ensure(dst.DC(), 100, 10) || !r.ensure(dst.DC(), 10, 100) {
			t.Fatal("strip reuse")
		}
		for range 24 {
			if !r.ensure(dst.DC(), 1, 1) {
				t.Fatal("solid patch")
			}
		}
		if !r.ensure(dst.DC(), 64, 64) || r.scratch != first {
			t.Fatal("small hot DIB churn")
		}
	}
}
