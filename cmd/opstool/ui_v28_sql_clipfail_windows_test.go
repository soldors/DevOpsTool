package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestD28ClipboardFailRetry(t *testing.T) {
	t.Skip("旧 SQL 右侧属性抽屉的复制控件已随抽屉移除")
	d, s, frame := day26ResultWindow(t)
	// 行复制按钮在详情栏，先打开详情栏以获得可点击的复制控件。
	d.app.inspector = true
	d.dispatch(day26FirstRow(t, d).action)
	d.paintFrame(0, frame, false)
	write := clipboardWriter
	t.Cleanup(func() { clipboardWriter = write })
	attempts := 0
	clipboardWriter = func(_ uintptr, _ string) bool {
		attempts++
		return false
	}
	clickCopy := func() {
		t.Helper()
		focusV6Action(t, d, "result-copy-row", 0)
		hit, _ := d.hits.focusRect(d.focusIndex)
		point := uintptr(hit.rect.Left+4) | uintptr(hit.rect.Top+4)<<16
		d.onMouseDown(point)
		d.onMouseUp(point)
	}
	clickCopy()
	if attempts != 1 || !strings.Contains(d.app.toast, "复制失败") {
		t.Fatalf("expected one failed attempt and feedback, got %d and %q", attempts, d.app.toast)
	}
	if !d.onKeyDown(vkDown) || s.view.selected != 1 {
		t.Fatalf("the result grid could not move to the next row: %d", s.view.selected)
	}
	d.paintFrame(0, frame, false)
	var copied []string
	clipboardWriter = func(_ uintptr, value string) bool {
		copied = append(copied, value)
		return true
	}
	clickCopy()
	if !reflect.DeepEqual(copied, []string{s.result.rows[1]["c"]}) || !strings.Contains(d.app.toast, "已复制") {
		t.Fatalf("clipboard retry wrote %q with feedback %q", copied, d.app.toast)
	}
}
