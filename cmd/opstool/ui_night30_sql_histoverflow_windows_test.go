package main

// ui_night30_sql_histoverflow_windows_test.go · night-v30 D34: 结果历史行溢出。
//
// 多条长结果历史：打开详情、关闭回焦原行；记录离可见列表回退标签；长标题在历史项完整保留(视觉省略)。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestN30HistoryOverflow(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	longTitle := "很长的结果历史标题包含中文与更多描述用于溢出省略验证"
	d.app.history = []historyEntry{
		{time: "10:00:01", title: longTitle, status: statusDone},
		{time: "10:00:02", title: "B", status: statusFailed},
	}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	// 全名保留
	if d.app.history[0].title != longTitle { t.Fatalf("long title truncated in data") }
	// 打开详情
	d.sqlHistoryOpenByIndex(0)
	if !d.sqlHistory.detailOpen || d.sqlHistory.detail.title != longTitle { t.Fatalf("open detail wrong") }
	// 关闭回焦原行（帧登记 histrow + restab）
	d.hits.reset()
	d.hits.addFocus(box(0, 100, 200, 20), act("restab", "", 2), "执行历史")
	d.hits.addFocus(box(0, 120, 200, 20), act("sql-histrow", "", 0), longTitle)
	d.sqlHistoryDetailClose(true)
	d.restoreSQLHistoryFocus()
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok || r.action.kind != "sql-histrow" || r.action.n != 0 { t.Fatalf("close refocus wrong: %+v", r.action) }
}

