package main

// ui_night30_sql_histanon_windows_test.go · night-v30 D24: 消息与历史详情匿名样本。
//
// 注入四种终态 + 历史前插/同名执行：历史条目为脱敏摘要、长消息不被截断(数据层)、打开/关闭详情回焦原行。
import "testing"

func TestN30HistoryAnon(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	longMsg := "这是一个较长的脱敏消息摘要，用于验证历史条目长消息在数据层不被截断以及详情可读。"
	// 四种终态 + 长消息 + 同名
	d.app.history = []historyEntry{
		{time: "10:00:01", title: "成功", status: statusDone},
		{time: "10:00:02", title: "空", status: statusDone},
		{time: "10:00:03", title: "失败", status: statusFailed, detail: longMsg},
		{time: "10:00:04", title: "取消", status: statusCanceled},
		{time: "10:00:05", title: "成功", status: statusDone}, // 同名
	}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	// 长消息保留
	if d.app.history[2].detail != longMsg { t.Fatalf("long message truncated") }
	// 打开第3条详情
	d.sqlHistoryOpenByIndex(2)
	if !d.sqlHistory.detailOpen || d.sqlHistory.detail.status != statusFailed { t.Fatalf("detail open wrong") }
	if d.sqlHistory.detail.detail != longMsg { t.Fatalf("detail long msg truncated") }
	// 前插新记录后关闭回焦原行(帧身份)：detail 值不变
	sel := d.sqlHistory.detail
	d.app.history = append([]historyEntry{{title: "NEW", status: statusDone}}, d.app.history...)
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	if d.sqlHistory.detail != sel { t.Fatalf("insert changed detail") }
	// 关闭回焦：原记录(帧 index 3 现)匹配
	d.hits.reset()
	d.hits.addFocus(box(0, 100, 200, 20), act("restab", "", 2), "执行历史")
	d.hits.addFocus(box(0, 120, 200, 20), act("sql-histrow", "", 3), "失败")
	d.sqlHistoryDetailClose(true)
	d.restoreSQLHistoryFocus()
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok || r.action.kind != "sql-histrow" { t.Fatalf("close refocus wrong: %+v", r.action) }
}
