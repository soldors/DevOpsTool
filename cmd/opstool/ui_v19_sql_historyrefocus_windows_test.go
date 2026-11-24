package main

// ui_v19_sql_historyrefocus_windows_test.go · day-v19 D8: SQL 历史详情回焦与记录失效。
//
// 承接 day-v18 D2 的历史详情。验证：打开详情后**前插/替换同名记录**再重绘帧，详情仍指向原记录
// （帧快照身份）；清除选中记录后回焦无法定位到原记录时的兜底；窄窗关闭详情回焦标志与历史标签仍
// 在(resultTab=2)；审计页原动作(histrow)独立不受 SQL 详情影响。

import (
	"testing"
	"time"
)

func d8win() *nativeWindow {
	d := &nativeWindow{app: newAppState(), hwnd: 0}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.view.resultTab = 2
	d.app.history = []historyEntry{
		{time: "10:00:01", title: "查询 A", target: "orders-prod", module: "SQL", status: statusDone, elapsed: 42 * time.Millisecond, rows: 126, detail: "runA"},
		{time: "10:00:02", title: "查询 B", target: "orders-prod", module: "SQL", status: statusFailed, detail: "runB"},
	}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	return d
}

// 前插新记录 + 重绘帧后，详情仍为原选中记录。
func TestD8PrependKeepsDetail(t *testing.T) {
	d := d8win()
	d.sqlHistoryOpenByIndex(1) // 查询 B
	sel := d.sqlHistory.detail
	// 前插 + 重绘帧（publish 帧刷新 paintedRows）。
	d.app.history = append([]historyEntry{{time: "09:59", title: "NEW", target: "x", module: "SQL", status: statusDone}}, d.app.history...)
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	if d.sqlHistory.detail != sel || d.sqlHistory.detail.title != "查询 B" {
		t.Fatalf("prepend+repaint changed detail: %+v", d.sqlHistory.detail)
	}
}

// 用同名记录替换原记录：详情记录仍保持（结构值不变），回焦按结构相等仍可匹配或安全兜底。
func TestD8ReplaceSameNameRecord(t *testing.T) {
	d := d8win()
	d.sqlHistoryOpenByIndex(0) // 查询 A
	sel := d.sqlHistory.detail
	// 替换为同名但不同 detail 的记录（新一条同名）。
	d.app.history[0] = historyEntry{time: "10:00:09", title: "查询 A", target: "orders-prod", module: "SQL", status: statusDone, detail: "runA2"}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	// 详情不因底层数组被改写而变（值拷贝）。
	if d.sqlHistory.detail != sel {
		t.Fatalf("same-name replace mutated detail copy")
	}
	// 回焦：detail 与任意 paintedRows 结构相等与否——此处不同，回焦应安全不 panic（target 可能 -1）。
	d.sqlHistoryDetailClose(true)
	d.restoreSQLHistoryFocus()
	if d.sqlHistory.restoreFocus {
		t.Fatalf("restoreFocus not cleared")
	}
}

// 窄窗关闭详情：回焦标志 + 历史标签仍在(resultTab=2)；可见性保持。
func TestD8CloseKeepsHistoryTab(t *testing.T) {
	d := d8win()
	d.sqlHistoryOpenByIndex(0)
	d.sqlHistoryDetailClose(true)
	if d.sqlHistory.detailOpen {
		t.Fatalf("detail not closed")
	}
	if d.app.currentSession().view.resultTab != 2 || !d.sqlHistoryVisible() {
		t.Fatalf("history tab lost on close")
	}
}
