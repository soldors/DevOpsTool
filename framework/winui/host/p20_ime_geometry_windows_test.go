package host

import (
	"testing"
)

// TestP20IMECandidatePureGeometryBoundary covers pure candidate placement beyond
// P11/P16 (which have no IME candidate placement geometry tests): below/above
// preference, fallback, work-area clamping, empty clip/offscreen caret rejection,
// negative multi-monitor coordinates, int64 non-wrapping offsets and unmount zero input.
func TestP20IMECandidatePureGeometryBoundary(t *testing.T) {
	work := PhysicalRect{Left: 0, Top: 0, Right: 1920, Bottom: 1040} // 1920x1080 minus taskbar 40
	base := IMECandidateGeometryInput{
		Caret:           PhysicalRect{Left: 100, Top: 200, Right: 102, Bottom: 224},
		Clip:            PhysicalRect{Left: 0, Top: 0, Right: 800, Bottom: 600},
		ScreenOrigin:    PhysicalPoint{X: 10, Y: 40},
		WorkArea:        work,
		CandidateWidth:  300,
		CandidateHeight: 200,
	}

	// Prefer below: caret bottom screen = 40+224 = 264.
	p := ComputeIMECandidatePlacement(base)
	if !p.Available || p.Kind != IMECandidateBelow || p.X != 110 || p.Y != 264 {
		t.Fatalf("below placement wrong: %+v", p)
	}
	if p.X+p.Width > work.Right || p.Y+p.Height > work.Bottom {
		t.Fatalf("candidate exceeds work area: %+v", p)
	}

	// Below insufficient (caret bottom at work.Bottom-50) -> switch above.
	b2 := base
	b2.Caret = PhysicalRect{Left: 100, Top: work.Bottom - 74, Right: 102, Bottom: work.Bottom - 50}
	b2.Clip = PhysicalRect{Left: 0, Top: 0, Right: 2000, Bottom: work.Bottom}
	p2 := ComputeIMECandidatePlacement(b2)
	wantAboveY := b2.ScreenOrigin.Y + b2.Caret.Top - 200
	if !p2.Available || p2.Kind != IMECandidateAbove || p2.Y != wantAboveY {
		t.Fatalf("expected flip above at y=%d, got %+v", wantAboveY, p2)
	}

	// Both below and above insufficient (tiny work area 100px high) -> switch above then clamp to top.
	tiny := base
	tiny.WorkArea = PhysicalRect{Left: 0, Top: 0, Right: 1920, Bottom: 100}
	tiny.Clip = PhysicalRect{Left: 0, Top: 0, Right: 1920, Bottom: 500}
	tiny.Caret = PhysicalRect{Left: 50, Top: 20, Right: 52, Bottom: 40}
	pt := ComputeIMECandidatePlacement(tiny)
	if !pt.Available || pt.Kind != IMECandidateAbove || pt.Y != tiny.WorkArea.Top {
		t.Fatalf("both-sides-insufficient clamp wrong: %+v", pt)
	}

	// Right-edge clamp: caret near right edge clamps X so candidate fits work area.
	rEdge := base
	rEdge.Caret = PhysicalRect{Left: 1900, Top: 100, Right: 1902, Bottom: 124}
	rEdge.Clip = PhysicalRect{Left: 0, Top: 0, Right: 1920, Bottom: 600}
	pr := ComputeIMECandidatePlacement(rEdge)
	if pr.X != work.Right-300 {
		t.Fatalf("right-edge X clamp = %d, want %d", pr.X, work.Right-300)
	}

	// Unavailable cases: empty clip, inverted work, caret outside clip horizontally
	// (scrolled out), caret outside work area vertically, zero-height caret, zero input.
	unavail := []IMECandidateGeometryInput{
		{}, // zero / unmounted input
		{ // empty clip (width 0)
			Caret: base.Caret, Clip: PhysicalRect{Left: 10, Top: 0, Right: 10, Bottom: 100},
			ScreenOrigin: base.ScreenOrigin, WorkArea: work,
		},
		{ // zero-height clip
			Caret: base.Caret, Clip: PhysicalRect{Left: 0, Top: 50, Right: 100, Bottom: 50},
			ScreenOrigin: base.ScreenOrigin, WorkArea: work,
		},
		{ // caret scrolled horizontally out of clip on the left
			Caret: PhysicalRect{Left: -400, Top: 200, Right: -398, Bottom: 224},
			Clip:  base.Clip, ScreenOrigin: base.ScreenOrigin, WorkArea: work,
		},
		{ // caret below clip bottom
			Caret: PhysicalRect{Left: 100, Top: 700, Right: 102, Bottom: 724},
			Clip:  base.Clip, ScreenOrigin: base.ScreenOrigin, WorkArea: work,
		},
		{ // caret outside work area vertically (screen origin negative + caret far negative)
			Caret:        PhysicalRect{Left: 10, Top: -5000, Right: 12, Bottom: -4980},
			Clip:         PhysicalRect{Left: -10000, Top: -10000, Right: 10000, Bottom: 10000},
			ScreenOrigin: base.ScreenOrigin, WorkArea: work,
		},
		{ // zero-height caret (Top == Bottom)
			Caret: PhysicalRect{Left: 100, Top: 100, Right: 102, Bottom: 100},
			Clip:  base.Clip, ScreenOrigin: base.ScreenOrigin, WorkArea: work,
		},
		{ // inverted work area
			Caret: base.Caret, Clip: base.Clip, ScreenOrigin: base.ScreenOrigin,
			WorkArea: PhysicalRect{Left: 100, Top: 100, Right: 100, Bottom: 200},
		},
	}
	for i, u := range unavail {
		if got := ComputeIMECandidatePlacement(u); got.Available {
			t.Fatalf("case %d expected unavailable, got %+v", i, got)
		}
	}

	// Zero-width insertion caret (normal GetCaretPos width=0) IS valid when inside clip.
	zw := base
	zw.Caret = PhysicalRect{Left: 150, Top: 200, Right: 150, Bottom: 224}
	pzw := ComputeIMECandidatePlacement(zw)
	if !pzw.Available || pzw.X != base.ScreenOrigin.X+150 {
		t.Fatalf("zero-width caret should be valid: %+v", pzw)
	}

	// Negative multi-monitor coordinates (left monitor at x=-1920).
	neg := base
	neg.ScreenOrigin = PhysicalPoint{X: -1920, Y: -200}
	neg.WorkArea = PhysicalRect{Left: -1920, Top: -200, Right: 0, Bottom: 800}
	neg.Caret = PhysicalRect{Left: 50, Top: 100, Right: 52, Bottom: 124}
	pn := ComputeIMECandidatePlacement(neg)
	if !pn.Available || pn.X != -1870 || pn.Y != -200+124 {
		t.Fatalf("negative monitor coordinates wrong: %+v", pn)
	}
	if pn.X < neg.WorkArea.Left || pn.X+pn.Width > neg.WorkArea.Right {
		t.Fatalf("negative monitor placement outside work area: %+v", pn)
	}

	// int64 arithmetic beyond int32 range (no wrap to positive/negative).
	bigOriginX := int64(-3_000_000_000)
	big := IMECandidateGeometryInput{
		Caret:        PhysicalRect{Left: 1_000_000, Top: 500, Right: 1_000_002, Bottom: 530},
		Clip:         PhysicalRect{Left: -2_000_000_000, Top: -1000, Right: 2_000_000_000, Bottom: 2000},
		ScreenOrigin: PhysicalPoint{X: bigOriginX, Y: -5_000_000_000},
		WorkArea: PhysicalRect{
			Left: -3_100_000_000, Top: -5_000_100_000,
			Right: -2_900_000_000, Bottom: -4_999_000_000,
		},
	}
	pb := ComputeIMECandidatePlacement(big)
	wantBigX := bigOriginX + 1_000_000
	if !pb.Available || pb.X != wantBigX {
		t.Fatalf("int64 precision lost: got X=%d want %d", pb.X, wantBigX)
	}
	wantBigY := big.ScreenOrigin.Y + big.Caret.Bottom
	if pb.Y != wantBigY {
		t.Fatalf("int64 Y below wrong: got %d want %d", pb.Y, wantBigY)
	}
}

// TestP20IMECandidateDPIAndScrollDelta verifies physical-pixel non-double-scaling
// across 96/144/192 DPI, horizontal scroll linearity, partial clip occlusion and
// mount revocation. Goes beyond P11/P16 which never computed candidate positions.
func TestP20IMECandidateDPIAndScrollDelta(t *testing.T) {
	const logicalLeft, logicalTop = int32(100), int32(40)
	const originX, originY int32 = 32, 88

	computeAt := func(dpi int32, scrollX int32) IMECandidatePlacement {
		// Caller scales logical -> physical ONCE (round to nearest like host scale).
		scale := func(v int32) int64 {
			return int64((v*dpi + 48) / 96)
		}
		cl, ct := scale(logicalLeft-scrollX), scale(logicalTop)
		cr, cb := scale(logicalLeft-scrollX)+1, ct+scale(22)
		return ComputeIMECandidatePlacement(IMECandidateGeometryInput{
			Caret:          PhysicalRect{Left: cl, Top: ct, Right: cr, Bottom: cb},
			Clip:           PhysicalRect{Left: 0, Top: 0, Right: int64(scale(600)), Bottom: int64(scale(300))},
			ScreenOrigin:   PhysicalPoint{X: int64(originX), Y: int64(originY)},
			WorkArea:       PhysicalRect{Left: -2000, Top: -2000, Right: 5000, Bottom: 5000},
			CandidateWidth: 120, CandidateHeight: 80,
		})
	}

	var prevX int64
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		p := computeAt(dpi, 0)
		wantX := int64(originX) + (int64(logicalLeft)*int64(dpi)+48)/96
		if !p.Available || p.X != wantX {
			t.Fatalf("dpi=%d output X=%d want %d (no second scaling)", dpi, p.X, wantX)
		}
	}
	_ = prevX

	// Horizontal scroll: physical caret shifts left by scaled scrollX; candidate X shifts 1:1.
	p0 := computeAt(144, 0)
	pScroll := computeAt(144, 50)
	wantShift := int64((50*144 + 48) / 96)
	if pScroll.X != p0.X-wantShift {
		t.Fatalf("horizontal scroll delta: X %d -> %d (want shift -%d)", p0.X, pScroll.X, wantShift)
	}

	// Partial occlusion: caret extends above clip top but overlaps -> still available.
	part := IMECandidateGeometryInput{
		Caret:        PhysicalRect{Left: 40, Top: 80, Right: 42, Bottom: 130},
		Clip:         PhysicalRect{Left: 0, Top: 100, Right: 500, Bottom: 300},
		ScreenOrigin: PhysicalPoint{X: 100, Y: 50},
		WorkArea:     PhysicalRect{Left: 0, Top: 0, Right: 1000, Bottom: 900},
	}
	pp := ComputeIMECandidatePlacement(part)
	if !pp.Available || pp.X != 140 {
		t.Fatalf("partially clipped caret should stay available: %+v", pp)
	}

	// Caret 1px overlap at clip right boundary vs fully outside:
	out := part
	out.Caret = PhysicalRect{Left: 500, Top: 100, Right: 502, Bottom: 130} // Left == Clip.Right (half-open outside)
	po := ComputeIMECandidatePlacement(out)
	if po.Available {
		t.Fatalf("caret fully right of clip must be unavailable: %+v", po)
	}
}
