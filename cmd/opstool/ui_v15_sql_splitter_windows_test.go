package main

// ui_v15_sql_splitter_windows_test.go · night-v15 D5: 分栏失捕获及子窗绘制边界。
//
// 参考 DevTools R09。驱动既有入口：拖拽比例 clamp（onMouseMove 逻辑等价 clampF）、
// 捕获恢复 endSplitDrag（幂等、清 dragSplit/splitterCaptured）、键盘 ↑↓ 到分栏边界
// （clampF 到上下限不变、不重复重排）。子窗/GDI 重绘由命令行 paintprobe 实测另附。

import "testing"

// 拖拽比例上下限钳制：连续到边界后不变；结果区高度变化 clamp 在 [0.12,0.85]。
func TestD5DragRatioClamp(t *testing.T) {
	r := 0.40
	// 连续上移到上限。
	for i := 0; i < 30; i++ {
		r = clampF(r+0.04, 0.12, 0.85)
	}
	if r != 0.85 {
		t.Fatalf("upper clamp=%v want 0.85", r)
	}
	// 连续下移到下限。
	for i := 0; i < 40; i++ {
		r = clampF(r-0.04, 0.12, 0.85)
	}
	if r != 0.12 {
		t.Fatalf("lower clamp=%v want 0.12", r)
	}
	// 边界内保持原值。
	if clampF(0.5, 0.12, 0.85) != 0.5 {
		t.Fatalf("in-range changed")
	}
}

// 拖动中失去捕获：endSplitDrag 清状态且幂等（鼠标抬起与 WM_CAPTURECHANGED 复用）。
func TestD5CaptureLossRecoveryIdempotent(t *testing.T) {
	d := &nativeWindow{}
	d.dragSplit = true
	d.splitterCaptured = true
	d.endSplitDrag()
	if d.dragSplit || d.splitterCaptured {
		t.Fatal("endSplitDrag did not clear drag/capture")
	}
	// 幂等：再次调用安全，不 panic。
	d.endSplitDrag()
	if d.dragSplit || d.splitterCaptured {
		t.Fatal("endSplitDrag not idempotent")
	}
	// 未在拖动时调用也安全。
	d2 := &nativeWindow{}
	d2.endSplitDrag()
}

// 键盘到分栏边界：↑ 反复到上限后比例不变（不重复重排）；currentRatio 默认 0.4。
func TestD5KeyboardSplitterBoundary(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	if d.currentRatio() != 0.4 {
		t.Fatalf("default ratio=%v want 0.4", d.currentRatio())
	}
	next := d.currentRatio()
	for i := 0; i < 30; i++ {
		next = clampF(next+0.04, 0.12, 0.85)
	}
	if next != 0.85 {
		t.Fatalf("keyboard up bound=%v want 0.85", next)
	}
	// 到边界后继续按 ↑：next==0.85 不变（调用方据此跳过 relayout）。
	again := clampF(0.85+0.04, 0.12, 0.85)
	if again != 0.85 {
		t.Fatalf("boundary must stay 0.85 for no-reflow")
	}
}
