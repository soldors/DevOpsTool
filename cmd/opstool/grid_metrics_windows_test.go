package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestCalcRowNumColWidthNoTruncation(t *testing.T) {
	prev := 0
	for _, n := range []int{10, 999, 3601, 100000} {
		w := calcRowNumColWidth(n, 1)
		if w < prev || w < 40 {
			t.Fatalf("rows=%d width=%d prev=%d", n, w, prev)
		}
		prev = w
	}
	if calcRowNumColWidth(3601, 1) < 48 {
		t.Fatalf("3601 rows width=%d", calcRowNumColWidth(3601, 1))
	}
	if calcRowNumColWidth(100000, 1) < 64 {
		t.Fatalf("100000 rows width=%d", calcRowNumColWidth(100000, 1))
	}
}

func TestVisibleColumnRangeBinary(t *testing.T) {
	offsets := make([]int64, 172)
	for i := 1; i <= 171; i++ {
		offsets[i] = offsets[i-1] + 10
	}
	cases := []struct {
		scroll, view int64
		first, last  int
	}{
		{0, 50, 0, 5},
		{950, 50, 95, 100},
		{1700, 50, 170, 171},
	}
	for _, c := range cases {
		first, last := visibleColumnRange(offsets, c.scroll, c.view)
		if first != c.first || last != c.last {
			t.Fatalf("scroll=%d first=%d last=%d want %d/%d", c.scroll, first, last, c.first, c.last)
		}
	}
}

func TestSlimCoreThumbBottomHitAndAbsoluteDrag(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144} {
		b := &SlimScrollBarCore{Vertical: true, DPI: dpi}
		b.SetMetrics(100, 10000, 500)
		track := box(0, 100, 10, 400)
		b.SetTrack(track)
		if b.Thumb != b.CalcThumbRect(track) {
			t.Fatalf("dpi=%d thumb draw/hit geometry diverged", dpi)
		}
		b.Pos = b.MaxPos
		b.recalcThumb()
		if b.Thumb.Bottom != track.Bottom {
			t.Fatalf("dpi=%d bottom thumb=%d track=%d", dpi, b.Thumb.Bottom, track.Bottom)
		}
		if onTrack, onThumb := b.HitTest(5, int(track.Bottom-1)); !onTrack || !onThumb {
			t.Fatalf("dpi=%d bottom pixel hit track=%v thumb=%v", dpi, onTrack, onThumb)
		}

		b.Pos = 500
		b.recalcThumb()
		center := (b.Thumb.Top + b.Thumb.Bottom) / 2
		before := b.Pos
		if !b.OnMouseDown(5, int(center)) {
			t.Fatalf("dpi=%d thumb down missed", dpi)
		}
		if b.Pos != before {
			t.Fatalf("dpi=%d thumb down jumped %d -> %d", dpi, before, b.Pos)
		}
		b.OnMouseMove(5, 9999)
		if b.Pos != b.MaxPos {
			t.Fatalf("dpi=%d outside drag pos=%d max=%d", dpi, b.Pos, b.MaxPos)
		}
		b.OnMouseMove(5, int(center))
		if b.Pos != before {
			t.Fatalf("dpi=%d return drag pos=%d want=%d", dpi, b.Pos, before)
		}
		b.OnMouseMove(5, -200)
		if b.Pos != 0 {
			t.Fatalf("dpi=%d negative drag pos=%d", dpi, b.Pos)
		}
		b.OnMouseUp()
	}
}

func TestSlimCoreTrackClickUsesAbsoluteTrackStart(t *testing.T) {
	b := &SlimScrollBarCore{Vertical: true, DPI: 96}
	b.SetMetrics(100, 10000, 0)
	b.SetTrack(wapi.RECT{Left: 300, Top: 600, Right: 310, Bottom: 1000})
	b.OnMouseDown(305, 800)
	if b.Pos <= 0 || b.Pos >= b.MaxPos {
		t.Fatalf("track click pos=%d max=%d", b.Pos, b.MaxPos)
	}
}
