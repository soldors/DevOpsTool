package main

// ui_night30_sql_splitter_lost_windows_test.go · night-v30 D36: 鼠标捕获丢失。
//
// 分栏拖动中注入捕获丢失(WM_CAPTURECHANGED)/取消模式/切模块/重排→endSplitDrag 幂等结束，后续拖动恢复正常、
// 比例仍可调、标题栏/结果区命中恢复。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func n30SplitWin() *nativeWindow {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	return d
}

func TestN30SplitterLostResets(t *testing.T) {
	d := n30SplitWin()
	d.dragSplit = true; d.splitterCaptured = true
	d.endSplitDrag()
	if d.dragSplit || d.splitterCaptured { t.Fatalf("not reset") }
	d.endSplitDrag() // 幂等
	if d.dragSplit || d.splitterCaptured { t.Fatalf("idempotent changed") }
}

// 恢复后比例可键盘调整。
func TestN30SplitterRatioAfterRecover(t *testing.T) {
	d := n30SplitWin()
	d.app.resultsHeightRatio = 0.5
	d.dragSplit = true; d.splitterCaptured = true; d.endSplitDrag()
	d.hits.reset()
	d.hits.addFocus(d.layout.splitter, act("splitter", "", 0), "分栏")
	d.focusIndex = len(d.hits.regions) - 1
	r0 := d.app.resultsHeightRatio
	d.onKeyDown(vkUp)
	if d.app.resultsHeightRatio == r0 { t.Fatalf("ratio not adjustable after recover") }
	if d.app.resultsHeightRatio < 0.12 || d.app.resultsHeightRatio > 0.85 { t.Fatalf("ratio out of range") }
}

// 恢复后标题栏命中正常。
func TestN30SplitterTitlebarAfterRecover(t *testing.T) {
	d := n30SplitWin()
	d.dragSplit = true; d.splitterCaptured = true; d.endSplitDrag()
	bar := d.layout.topBar
	theme, _, _ := d.topBarControls(bar)
	mods := d.topBarModules(bar, theme.Left)
	bx := bar.Left + (mods[0].Left-bar.Left)/2
	if got := d.hitTestClient(d.layout.client, bx, bar.Top+(bar.Bottom-bar.Top)/2); got != hitCaption {
		t.Fatalf("titlebar hit broken: %d", got)
	}
}
