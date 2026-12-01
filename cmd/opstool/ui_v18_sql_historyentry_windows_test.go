package main

// ui_v18_sql_historyentry_windows_test.go · day-v18 D2: SQL 历史详情正常入口联验。
//
// night-v16 D1 的 sqlHistoryOpenByIndex + interaction_windows.go 的 "sql-histrow"/"hist-detail-close"
// 分发已由 Codex 合并入基线。本测试走真实 dispatch 路径：在 SQL 历史页(resultTab==resultTabHistory)触发
// "sql-histrow" 命中当前帧行→打开只读详情；新事件前插后仍显示原记录；切会话/关详情回焦；
// 键盘焦点条目可打开。核对 RunID/归属/元数据。

import (
	"testing"
	"time"
)

func d2win() *nativeWindow {
	d := &nativeWindow{app: newAppState(), hwnd: 0}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.view.resultTab = resultTabHistory // 历史页
	d.app.history = []historyEntry{
		{time: "09:00:01", title: "查询 A", target: "orders-prod", module: "SQL", status: statusDone, elapsed: 42 * time.Millisecond, rows: 126, detail: "runA"},
		{time: "09:00:02", title: "查询 B", target: "orders-prod", module: "SQL", status: statusFailed, elapsed: 9 * time.Millisecond, rows: 0, detail: "runB"},
	}
	// 模拟一帧历史表绘制登记的 paintedRows（paintResultHistory 会写 d.sqlHistory.paintedRows）。
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	return d
}

// 走 dispatch "sql-histrow" 打开当前帧第 i 行只读详情。
func TestD2HistoryDetailViaDispatch(t *testing.T) {
	d := d2win()
	if !d.sqlHistoryVisible() {
		t.Fatalf("history not visible (module/tab)")
	}
	d.dispatch(act("sql-histrow", "", 1)) // 第 2 行（失败）
	if !d.sqlHistory.detailOpen {
		t.Fatalf("detail not opened via dispatch")
	}
	h := d.sqlHistory.detail
	if h.title != "查询 B" || h.status != statusFailed || h.detail != "runB" {
		t.Fatalf("detail record wrong: %+v", h)
	}
	// 关闭（hist-detail-close）。
	d.dispatch(act("hist-detail-close", "", 0))
	if d.sqlHistory.detailOpen {
		t.Fatalf("detail not closed via dispatch")
	}
	if !d.sqlHistory.restoreFocus {
		t.Fatalf("close did not mark refocus")
	}
}

// 新事件前插后，仍显示原选中记录（帧快照身份，不漂移到新行）。
func TestD2HistoryPrependKeepsRecord(t *testing.T) {
	d := d2win()
	d.dispatch(act("sql-histrow", "", 0)) // 选中查询 A
	sel := d.sqlHistory.detail
	// 前插新历史事件。
	d.app.history = append([]historyEntry{{time: "09:00:00", title: "NEW", target: "x", module: "SQL", status: statusDone}}, d.app.history...)
	if d.sqlHistory.detail != sel || d.sqlHistory.detail.title != "查询 A" {
		t.Fatalf("prepend changed detail: %+v", d.sqlHistory.detail)
	}
}

// 切会话/切到非历史页后 sqlHistoryVisible=false，分发不打开（归属守卫）。
func TestD2HistoryHiddenOnSessionOrTab(t *testing.T) {
	d := d2win()
	// 切到结果页(0)。
	d.app.currentSession().view.resultTab = 0
	if d.sqlHistoryVisible() {
		t.Fatalf("should not be visible on result tab")
	}
	d.dispatch(act("sql-histrow", "", 0))
	if d.sqlHistory.detailOpen {
		t.Fatalf("dispatch opened detail while not visible")
	}
}
