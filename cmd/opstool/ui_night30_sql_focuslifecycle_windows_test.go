package main

// ui_night30_sql_focuslifecycle_windows_test.go · night-v30 D1: SQL 结果焦点的生命周期。
//
// 重绘后焦点链重建，clampFocusIndex 夹紧 focusIndex 到有效范围：控件数减少(换页/切消息/关闭详情)后焦点
// 不悬空、仍落在有效可接收键的控件。空焦点链和无控件焦点均保留 -1。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func n30Win() *nativeWindow {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	return d
}

// 焦点悬空夹紧：focusIndex 超出重建后 focusCount → 夹到末位有效。
func TestN30FocusClampAfterShrink(t *testing.T) {
	d := n30Win()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 60, 20), act("page", "", -1), "上一页")
	d.hits.addFocus(box(60, 0, 60, 20), act("page", "", 1), "下一页")
	d.focusIndex = 10 // 旧焦点（此前控件更多）
	d.clampFocusIndex()
	if d.focusIndex != 1 {
		t.Fatalf("focus not clamped to last valid: %d", d.focusIndex)
	}
	if _, ok := d.hits.focusRect(d.focusIndex); !ok {
		t.Fatalf("clamped focus not resolvable")
	}
}

func TestN30FocusClampPreservesNoControlFocus(t *testing.T) {
	d := n30Win()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.hits.reset()
	d.focusIndex = 5
	d.clampFocusIndex()
	if d.focusIndex != -1 {
		t.Fatalf("empty focus chain should set -1, got %d", d.focusIndex)
	}
	d.hits.addFocus(box(0, 0, 60, 20), act("filter", "", 0), "筛选")
	d.focusIndex = -1
	d.clampFocusIndex()
	if d.focusIndex != -1 {
		t.Fatalf("repaint assigned a control despite no control focus: %d", d.focusIndex)
	}
}

// 有效范围不变：正常 focusIndex 保持，且可解析。
func TestN30FocusClampPreserves(t *testing.T) {
	d := n30Win()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 60, 20), act("filter", "", 0), "筛选")
	d.hits.addFocus(box(60, 0, 60, 20), act("page", "", 1), "下一页")
	d.focusIndex = 1
	d.clampFocusIndex()
	if d.focusIndex != 1 {
		t.Fatalf("valid focus changed: %d", d.focusIndex)
	}
	if r, ok := d.hits.focusRect(d.focusIndex); !ok || r.action.kind != "page" {
		t.Fatalf("focus control wrong after clamp")
	}
}

func TestN30MouseSelectedRowCopyAfterRepaint(t *testing.T) {
	d, s, frame := day26ResultWindow(t)
	row := day26FirstRow(t, d)
	point := uintptr(row.rect.Left+4) | uintptr(row.rect.Top+4)<<16
	d.onMouseDown(point)
	d.onMouseUp(point)
	if s.view.selected != 0 {
		t.Fatalf("mouse should select the first row, got %d", s.view.selected)
	}
	d.paintFrame(0, frame, false)

	writer := clipboardWriter
	t.Cleanup(func() { clipboardWriter = writer })
	var copied []string
	clipboardWriter = func(_ uintptr, value string) bool {
		copied = append(copied, value)
		return true
	}
	if !d.copyResultRowShortcut() || len(copied) != 1 || copied[0] != s.result.rows[0]["c"] {
		focus, _ := d.hits.focusRect(d.focusIndex)
		t.Fatalf("result copy after repaint: focus=%q copied=%q", focus.action.kind, copied)
	}
}
