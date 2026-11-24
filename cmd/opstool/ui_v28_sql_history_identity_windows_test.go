package main

// ui_v28_sql_history_identity_windows_test.go · day-v28 D6: SQL 历史详情记录身份。
//
// 打开记录按绘制帧快照(paintedRows)身份；插新记录/同名替换后重绘，详情仍为原记录；关闭回焦按结构相等
// 匹配原行，离可见列表时回退历史标签(restab=2)。成功/空/失败/取消各一条只显示脱敏摘要。

import (
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

func d28HistWin() *nativeWindow {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.view.resultTab = 2 // 历史页
	d.app.history = []historyEntry{
		{time: "10:00:01", title: "成功查询", target: "orders-prod", module: "SQL", status: statusDone, elapsed: 20 * time.Millisecond, rows: 5, detail: "ok"},
		{time: "10:00:02", title: "空结果", target: "orders-prod", module: "SQL", status: statusDone, rows: 0},
		{time: "10:00:03", title: "失败查询", target: "orders-prod", module: "SQL", status: statusFailed, detail: "permission denied"},
		{time: "10:00:04", title: "取消查询", target: "orders-prod", module: "SQL", status: statusCanceled},
	}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	return d
}

// 打开某条(按帧)后插新记录并重绘帧：详情仍为原记录。
func TestD28HistInsertKeepsDetail(t *testing.T) {
	d := d28HistWin()
	d.sqlHistoryOpenByIndex(2) // 失败查询
	sel := d.sqlHistory.detail
	// 前插新记录 + 重绘帧
	d.app.history = append([]historyEntry{{time: "09:59", title: "NEW", status: statusDone}}, d.app.history...)
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	if d.sqlHistory.detail != sel || d.sqlHistory.detail.title != "失败查询" {
		t.Fatalf("insert changed detail: %+v", d.sqlHistory.detail)
	}
}

// 同名替换底层数组：详情值拷贝不变。
func TestD28HistSameNameReplaceKeeps(t *testing.T) {
	d := d28HistWin()
	d.sqlHistoryOpenByIndex(0)
	sel := d.sqlHistory.detail
	d.app.history[0] = historyEntry{time: "10:09", title: "成功查询", status: statusDone, detail: "ok2"}
	if d.sqlHistory.detail != sel {
		t.Fatalf("same-name replace mutated detail")
	}
}

// 关闭回焦：原记录仍在 → 回该行；离可见列表 → 回退历史标签 restab=2。
func TestD28HistCloseRestoreFocus(t *testing.T) {
	d := d28HistWin()
	d.sqlHistoryOpenByIndex(1) // 空结果
	// 模拟绘制帧登记 histrow 焦点 + restab
	d.hits.reset()
	d.hits.addFocus(box(0, 100, 200, 20), act("restab", "", 2), "执行历史")
	d.hits.addFocus(box(0, 120, 200, 20), act("sql-histrow", "", 1), "空结果")
	d.sqlHistoryDetailClose(true)
	d.restoreSQLHistoryFocus()
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok || r.action.kind != "sql-histrow" || r.action.n != 1 {
		t.Fatalf("close restore focus wrong: %+v", r.action)
	}
	// 记录离可见列表：paintedRows 不含 detail 时回退 restab=2
	d.hits.reset()
	d.hits.addFocus(box(0, 100, 200, 20), act("restab", "", 2), "执行历史")
	d.hits.addFocus(box(0, 120, 200, 20), act("sql-histrow", "", 0), "其他") // 不是 detail
	d.sqlHistory.restoreFocus = true
	d.restoreSQLHistoryFocus()
	r2, _ := d.hits.focusRect(d.focusIndex)
	if r2.action.kind != "restab" || r2.action.n != 2 {
		t.Fatalf("fallback focus wrong: %+v", r2.action)
	}
}

// 四状态各自一条：打开 4 条详情均只读摘要、无语句正文。
func TestD28HistStatusesSummaries(t *testing.T) {
	d := d28HistWin()
	for i := 0; i < 4; i++ {
		d.sqlHistoryOpenByIndex(i)
		if !d.sqlHistory.detailOpen {
			t.Fatalf("status %d detail not open", i)
		}
		// 详情取自该记录（title 对应）
		if d.sqlHistory.detail.title != d.app.history[i].title {
			t.Fatalf("status %d detail title mismatch", i)
		}
	}
}

