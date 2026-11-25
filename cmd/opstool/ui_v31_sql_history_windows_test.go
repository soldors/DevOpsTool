package main

// ui_v31_sql_history_windows_test.go · v31 D31-03 历史详情 组7 (D3231–D3235)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31hist() *nativeWindow {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	d.app.history = []historyEntry{
		{time: "10:00:01", title: "成功", status: statusDone},
		{time: "10:00:02", title: "空", status: statusDone},
		{time: "10:00:03", title: "失败", status: statusFailed, detail: "err"},
		{time: "10:00:04", title: "取消", status: statusCanceled},
		{time: "10:00:05", title: "成功", status: statusDone}, // 同名
	}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	return d
}

// D3231: 成功/空/失败/取消 四种详情入口均可打开。
func TestV31FourDetailEntries(t *testing.T) {
	d := v31hist()
	for i := 0; i < 4; i++ {
		d.sqlHistoryOpenByIndex(i)
		if !d.sqlHistory.detailOpen || d.sqlHistory.detail.status != d.app.history[i].status {
			t.Fatalf("detail %d open wrong", i)
		}
	}
}

// D3232: 前插新记录仍显示原身份(帧快照身份)。
func TestV31FrontInsertKeepsIdentity(t *testing.T) {
	d := v31hist()
	d.sqlHistoryOpenByIndex(2) // 失败
	sel := d.sqlHistory.detail
	d.app.history = append([]historyEntry{{title: "NEW", status: statusDone}}, d.app.history...)
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	if d.sqlHistory.detail != sel || d.sqlHistory.detail.title != "失败" { t.Fatalf("insert changed identity") }
}

// D3233: 同名记录选择不同项(索引0与4同名 但可分别打开，detail 指向所选记录)。
func TestV31SameNameDifferentItem(t *testing.T) {
	d := v31hist()
	d.sqlHistoryOpenByIndex(0)
	t0 := d.sqlHistory.detail.time
	d.sqlHistoryOpenByIndex(4)
	t4 := d.sqlHistory.detail.time
	if t0 == t4 { t.Fatalf("same-name picks same item? %q==%q", t0, t4) }
}

// D3234: 过滤令原记录失效则安全收起(paintedRows 不含 detail → restore fallback)。
func TestV31FilterInvalidatesDetail(t *testing.T) {
	d := v31hist()
	d.sqlHistoryOpenByIndex(2)
	d.hits.reset(); d.hits.addFocus(box(0, 100, 200, 20), act("restab", "", 2), "执行历史")
	d.sqlHistory.restoreFocus = true
	// paintedRows 不含 detail(过滤后)
	d.sqlHistory.paintedRows = []historyEntry{{title: "其他", status: statusDone}}
	d.restoreSQLHistoryFocus()
	r, _ := d.hits.focusRect(d.focusIndex)
	if r.action.kind != "restab" { t.Fatalf("filter invalidation should fallback to restab, got %v", r.action.kind) }
}

// D3235: 键盘关闭后回焦(esc close → restore to histrow)。
func TestV31KeyboardCloseRefocus(t *testing.T) {
	d := v31hist()
	d.sqlHistoryOpenByIndex(1)
	d.hits.reset()
	d.hits.addFocus(box(0, 100, 200, 20), act("sql-histrow", "", 1), "空")
	d.sqlHistoryDetailClose(true)
	d.restoreSQLHistoryFocus()
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok || r.action.kind != "sql-histrow" { t.Fatalf("keyboard close refocus wrong: %v", r.action.kind) }
}
