package main

import "testing"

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
