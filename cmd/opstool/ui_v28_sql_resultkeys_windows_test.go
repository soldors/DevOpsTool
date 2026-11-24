package main

// ui_v28_sql_resultkeys_windows_test.go · day-v28 D1: 结果区键盘路由（输入/侧栏隔离 + 网格焦点位）。
//
// onResultRowKey 上下键仅在焦点非文本输入/非侧栏导航时移动结果行；查找/资源搜索/结果筛选/侧栏 browse
// 聚焦时上下键不触发行选择；空结果或非结果页不产生选中；结果网格有自然 Tab 焦点位(action result-grid)。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func d28KeyWin(rows int) (*nativeWindow, *session) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	cols := []column{{key: "a", label: "名"}}
	res := &resultSnapshot{status: statusDone, runID: "k", columns: cols}
	for i := 0; i < rows; i++ {
		res.rows = append(res.rows, cellRow{"a": "r"})
	}
	s.result = res
	s.view.selected = -1
	return d, s
}

// 文本输入聚焦：上下键不移动结果行。
func TestD28RowKeyBlockedInTextInput(t *testing.T) {
	for _, kind := range []string{"sql-find-input", "sql-obj-search", "filter"} {
		d, s := d28KeyWin(5)
		d.hits.reset()
		d.hits.addFocus(box(0, 0, 100, 20), act(kind, "", 0), kind)
		d.focusIndex = len(d.hits.regions) - 1
		if d.onResultRowKey(vkDown) {
			t.Fatalf("%s focus: Up/Down should not move result row", kind)
		}
		if s.view.selected != -1 {
			t.Fatalf("%s focus: selected changed to %d", kind, s.view.selected)
		}
	}
}

// 侧栏 browse 聚焦：上下键不移动结果行。
func TestD28RowKeyBlockedInSidebar(t *testing.T) {
	d, s := d28KeyWin(5)
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 100, 40), act2("browse", "orders-prod", ""), "orders-prod")
	d.focusIndex = len(d.hits.regions) - 1
	if d.onResultRowKey(vkDown) {
		t.Fatalf("sidebar focus should not move result row")
	}
	if s.view.selected != -1 {
		t.Fatalf("sidebar focus changed selection")
	}
}

// 无文本/侧栏焦点：上下键移动结果行（自然键盘）。
func TestD28RowKeyMovesUnderGridFocus(t *testing.T) {
	d, s := d28KeyWin(5)
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 400, 200), act("result-grid", "", 0), "结果网格")
	d.focusIndex = len(d.hits.regions) - 1
	if !d.onResultRowKey(vkDown) {
		t.Fatalf("grid focus Up/Down should move selection")
	}
	if s.view.selected != 0 {
		t.Fatalf("first down should select row 0, got %d", s.view.selected)
	}
	d.onResultRowKey(vkDown)
	if s.view.selected != 1 {
		t.Fatalf("down again should select 1, got %d", s.view.selected)
	}
	d.onResultRowKey(vkUp)
	if s.view.selected != 0 {
		t.Fatalf("up should select 0, got %d", s.view.selected)
	}
}

// 空结果 / 非结果页：无选中。
func TestD28RowKeyEmptyOrOtherTab(t *testing.T) {
	d, s := d28KeyWin(0)
	if d.onResultRowKey(vkDown) {
		t.Fatalf("empty result should not handle row key")
	}
	if s.view.selected != -1 {
		t.Fatalf("empty result produced selection %d", s.view.selected)
	}
	d2, _ := d28KeyWin(5)
	d2.app.currentSession().view.resultTab = 1
	if d2.onResultRowKey(vkDown) {
		t.Fatalf("non-result tab should not handle row key")
	}
}

