package main

// ui_v28_sql_resultkeys_inc_windows_test.go · day-v28 D1 增量: 导出/分页焦点不抢占上下键。
//
// Codex 复现：导出焦点时 onKeyDown(vkDown) 把结果从「未选中」改为第 0 行。修复后仅结果网格/行/复制按钮
// 或无定位焦点处理上下键；导出、分页、筛选等焦点不触发行选择。回归 Tab 进入网格、鼠标选行、输入焦点。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func d28IncWin(rows int) (*nativeWindow, *session) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	res := &resultSnapshot{status: statusDone, runID: "k", columns: []column{{key: "a", label: "名"}}}
	for i := 0; i < rows; i++ {
		res.rows = append(res.rows, cellRow{"a": "r"})
	}
	s.result = res
	s.view.selected = -1
	return d, s
}

// 导出焦点：Up/Down 不把 -1 改 0（不再误选）。
func TestD28IncExportFocusNoRowMove(t *testing.T) {
	d, s := d28IncWin(5)
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 90, 24), act("export", "", 0), "导出")
	d.focusIndex = len(d.hits.regions) - 1
	if d.onResultRowKey(vkDown) {
		t.Fatalf("export focus: Up/Down should not move result row")
	}
	if s.view.selected != -1 {
		t.Fatalf("export focus changed selection to %d", s.view.selected)
	}
}

// 分页焦点：Up/Down 不动结果行。
func TestD28IncPageFocusNoRowMove(t *testing.T) {
	d, s := d28IncWin(5)
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 60, 24), act("page", "", 1), "下一页")
	d.focusIndex = len(d.hits.regions) - 1
	if d.onResultRowKey(vkDown) {
		t.Fatalf("page focus should not move result row")
	}
	if s.view.selected != -1 {
		t.Fatalf("page focus changed selection")
	}
}

// 鼠标选行后（无定位焦点）：上下键仍可移动。
func TestD28IncMouseSelectedThenKey(t *testing.T) {
	d, s := d28IncWin(5)
	d.hits.reset()
	d.focusIndex = -1 // 无定位焦点（鼠标选行后）
	s.view.selected = 2
	if !d.onResultRowKey(vkDown) {
		t.Fatalf("no-focus Up/Down should move row")
	}
	if s.view.selected != 3 {
		t.Fatalf("down expected 3 got %d", s.view.selected)
	}
}

// 复制按钮焦点：允许上下键（属结果区内）。
func TestD28IncCopyButtonFocusAllows(t *testing.T) {
	d, s := d28IncWin(5)
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 80, 24), act("result-copy-row", "", 0), "复制")
	d.focusIndex = len(d.hits.regions) - 1
	if !d.onResultRowKey(vkDown) {
		t.Fatalf("result-copy-row focus should allow row key")
	}
	if s.view.selected != 0 {
		t.Fatalf("copy-button focus down expected 0 got %d", s.view.selected)
	}
}
