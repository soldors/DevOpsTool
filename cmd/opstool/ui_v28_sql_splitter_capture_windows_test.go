package main

// ui_v28_sql_splitter_capture_windows_test.go · day-v28 D30: 分栏捕获丢失与恢复。
//
// 分栏拖动中失去捕获(WM_CAPTURECHANGED)/结束时 endSplitDrag 幂等：清 dragSplit/splitterCaptured（释放捕获
// 状态），之后分栏比例仍可经键盘(上下键 splitter 焦点)调整；标题栏/结果区 hit 正常。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func d30Win() *nativeWindow {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	return d
}

// 拖动中失捕获：endSplitDrag 清状态；再调幂等无害。
func TestD30CaptureLossResets(t *testing.T) {
	d := d30Win()
	d.dragSplit = true
	d.splitterCaptured = true
	d.endSplitDrag()
	if d.dragSplit || d.splitterCaptured {
		t.Fatalf("endSplitDrag did not clear: drag=%v cap=%v", d.dragSplit, d.splitterCaptured)
	}
	// 幂等：再次调用不 panic、状态保持
	d.endSplitDrag()
	if d.dragSplit || d.splitterCaptured {
		t.Fatalf("idempotent endSplitDrag changed state")
	}
}

// 未拖动时 endSplitDrag 早返回不改比例。
func TestD30NoDragNoop(t *testing.T) {
	d := d30Win()
	before := d.app.resultsHeightRatio
	d.endSplitDrag()
	if d.app.resultsHeightRatio != before {
		t.Fatalf("noop endSplitDrag changed ratio")
	}
}

// 恢复后分栏比例仍可键盘调整（splitter 焦点上下键）。
func TestD30RatioAdjustableAfterRecover(t *testing.T) {
	d := d30Win()
	d.app.resultsHeightRatio = 0.5
	d.hits.reset()
	d.hits.addFocus(d.layout.splitter, act("splitter", "", 0), "分栏")
	d.focusIndex = len(d.hits.regions) - 1
	r0 := d.app.resultsHeightRatio
	d.onKeyDown(vkUp) // 增大结果区
	if d.app.resultsHeightRatio == r0 {
		t.Fatalf("splitter Up did not adjust ratio after recover")
	}
	// 比例在合法范围
	if d.app.resultsHeightRatio < 0.12 || d.app.resultsHeightRatio > 0.85 {
		t.Fatalf("ratio out of range: %v", d.app.resultsHeightRatio)
	}
}

// 恢复后标题栏命中正常（hitCaption 空区）。
func TestD30TitlebarHitAfterRecover(t *testing.T) {
	d := d30Win()
	d.dragSplit = true; d.splitterCaptured = true
	d.endSplitDrag()
	bar := d.layout.topBar
	theme, _, _ := d.topBarControls(bar)
	mods := d.topBarModules(bar, theme.Left)
	bx := bar.Left + (mods[0].Left-bar.Left)/2
	by := bar.Top + (bar.Bottom-bar.Top)/2
	if got := d.hitTestClient(d.layout.client, bx, by); got != hitCaption {
		t.Fatalf("titlebar hit broken after recover: %d", got)
	}
}
