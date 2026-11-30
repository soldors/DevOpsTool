package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestSlimScrollBarCoreLargeContentAndTrackClick(t *testing.T) {
	b := &SlimScrollBarCore{Vertical: true, DPI: 96}
	b.SetMetrics(100, 100000, 99900)
	if !b.Visible || b.MaxPos != 99900 || b.Pos != 99900 {
		t.Fatalf("large metrics visible=%v max=%d pos=%d", b.Visible, b.MaxPos, b.Pos)
	}
	b.SetTrack(box(0, 0, 10, 500))
	if b.Thumb.Bottom <= b.Thumb.Top || b.Thumb.Top < 0 || b.Thumb.Bottom > 500 {
		t.Fatalf("thumb out of track: %+v", b.Thumb)
	}
	b.Pos = 0
	b.recalcThumb()
	if b.Thumb.Top != 0 {
		t.Fatalf("top thumb=%d", b.Thumb.Top)
	}
	b.Pos = 99900
	b.recalcThumb()
	if b.Thumb.Bottom != 500 {
		t.Fatalf("bottom thumb=%d", b.Thumb.Bottom)
	}
	// 点击轨道中部：滑块中心跳到点击处并进入拖拽。
	b.Pos = 0
	b.recalcThumb()
	if !b.OnMouseDown(5, 250) {
		t.Fatal("track click not consumed")
	}
	if !b.Dragging || b.Pos <= 0 || b.Pos >= 99900 {
		t.Fatalf("track jump pos=%d dragging=%v", b.Pos, b.Dragging)
	}
	b.OnMouseUp()
	b.OnMouseLeave()
	if b.Dragging || b.Hover {
		t.Fatalf("state after leave: drag=%v hover=%v", b.Dragging, b.Hover)
	}
	if got := b.OnMouseDown(50, 50); got {
		t.Fatal("outside track consumed")
	}
}

func TestSlimScrollBarCoreHiddenWhenContentFits(t *testing.T) {
	b := &SlimScrollBarCore{Vertical: true, DPI: 96}
	b.SetMetrics(500, 200, 0)
	if b.Visible || b.MaxPos != 0 || b.Pos != 0 {
		t.Fatalf("content fits: %+v", b)
	}
	b.SetTrack(box(0, 0, 10, 500))
	if b.Thumb != (wapi.RECT{}) {
		t.Fatalf("hidden thumb=%+v", b.Thumb)
	}
}

func TestCalcThumbGeometryBounds(t *testing.T) {
	if off, n := calcThumbGeometry(0, 0, 10, 100, 28); off != 0 || n != 0 {
		t.Fatalf("不可滚: off=%d len=%d", off, n)
	}
	if off, n := calcThumbGeometry(0, 90, 10, 100, 5); off != 0 || n != 10 {
		t.Fatalf("顶部: off=%d len=%d", off, n)
	}
	if off, n := calcThumbGeometry(90, 90, 10, 100, 5); off != 90 || n != 10 {
		t.Fatalf("底部: off=%d len=%d", off, n)
	}
	if off, n := calcThumbGeometry(5000, 10000, 1, 100, 28); n != 28 || off != 36 {
		t.Fatalf("最小滑块: off=%d len=%d", off, n)
	}
	if off, n := calcThumbGeometry(-3, 90, 10, 100, 5); off != 0 || n != 10 {
		t.Fatalf("负位置钳位: off=%d len=%d", off, n)
	}
}

func TestDragOffsetToPos(t *testing.T) {
	if got := dragOffsetToPos(0, 0, 100, 20, 1000); got != 0 {
		t.Fatalf("顶部=%d", got)
	}
	if got := dragOffsetToPos(80, 0, 100, 20, 1000); got != 1000 {
		t.Fatalf("底部=%d", got)
	}
	if got := dragOffsetToPos(40, 0, 100, 20, 1000); got != 500 {
		t.Fatalf("中点=%d", got)
	}
	if got := dragOffsetToPos(-50, 0, 100, 20, 1000); got != 0 {
		t.Fatalf("低钳位=%d", got)
	}
	if got := dragOffsetToPos(999, 0, 100, 20, 1000); got != 1000 {
		t.Fatalf("高钳位=%d", got)
	}
	if got := dragOffsetToPos(40, 10, 100, 100, 1000); got != 0 {
		t.Fatalf("不可拖=%d", got)
	}
}
