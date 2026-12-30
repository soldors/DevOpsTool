package main

// ui_v16_sql_historydetail_windows_test.go · night-v16 D1: SQL 执行历史只读详情 + 前插保原记录。
//
// 驱动本线实现 sqlHistoryOpenByIndex / sqlHistoryOpen / sqlHistoryDetailClose /
// restoreSQLHistoryFocus：覆盖成功/空结果/失败/取消 四类记录的元数据投影；前插新记录后仍显示
// 原选中记录（帧快照 paintedRows 身份）；关闭后回焦（结构相等身份）。

import (
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

func d1Hist() *nativeWindow {
	d := &nativeWindow{app: newAppState()}
	d.app.history = []historyEntry{
		{time: "10:00:01", title: "SELECT a", target: "orders-prod", module: "SQL", status: statusDone, elapsed: 42 * time.Millisecond, rows: 126},
		{time: "10:00:02", title: "SELECT b", target: "orders-prod", module: "SQL", status: statusDone, elapsed: 7 * time.Millisecond, rows: 0}, // 空结果
		{time: "10:00:03", title: "SELECT c", target: "inv", module: "SQL", status: statusFailed, elapsed: 15 * time.Millisecond, rows: 0},
		{time: "10:00:04", title: "SELECT d", target: "orders-prod", module: "SQL", status: statusCanceled, elapsed: 31 * time.Millisecond, rows: 0},
	}
	// 模拟一次历史表绘制帧快照。
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	return d
}

// 覆盖成功/空/失败/取消四类记录的只读元数据投影。
func TestD1HistoryDetailMetadata(t *testing.T) {
	d := d1Hist()
	cases := []struct {
		idx    int
		status status
		rows   int
	}{
		{0, statusDone, 126},
		{1, statusDone, 0},     // 空结果
		{2, statusFailed, 0},   // 失败
		{3, statusCanceled, 0}, // 取消
	}
	for _, c := range cases {
		if !d.sqlHistoryOpenByIndex(c.idx) {
			t.Fatalf("open idx %d failed", c.idx)
		}
		if !d.sqlHistory.detailOpen {
			t.Fatalf("detail not open")
		}
		h := d.sqlHistory.detail
		if h.status != c.status || h.rows != c.rows {
			t.Fatalf("idx %d detail status=%d rows=%d want %d/%d", c.idx, h.status, h.rows, c.status, c.rows)
		}
		if h.time == "" || h.target == "" || h.module == "" {
			t.Fatalf("idx %d missing metadata: %+v", c.idx, h)
		}
	}
}

// 前插新记录后，仍显示原选中记录（帧快照身份，不漂移到新行）。
func TestD1HistoryDetailPrependKeepsRecord(t *testing.T) {
	d := d1Hist()
	if !d.sqlHistoryOpenByIndex(2) { // 选中 SELECT c（失败）
		t.Fatal("open idx2")
	}
	selected := d.sqlHistory.detail
	// 后台事件前插一条新记录（模拟 api_live 的 history 前插）。
	d.app.history = append([]historyEntry{{time: "10:00:00", title: "NEW", target: "x", module: "SQL", status: statusDone}}, d.app.history...)
	// 详情仍为原记录（不因 app.history 变化而变）。
	if d.sqlHistory.detail != selected {
		t.Fatalf("prepend changed detail record: %+v vs %+v", d.sqlHistory.detail, selected)
	}
	if d.sqlHistory.detail.title != "SELECT c" {
		t.Fatalf("detail title drifted to %q", d.sqlHistory.detail.title)
	}
}

// 关闭详情并回焦：restore=true 时关闭后标记回焦，restoreSQLHistoryFocus 匹配原记录行。
func TestD1HistoryDetailCloseRefocus(t *testing.T) {
	d := d1Hist()
	if !d.sqlHistoryOpenByIndex(1) {
		t.Fatal("open")
	}
	d.sqlHistoryDetailClose(true)
	if d.sqlHistory.detailOpen {
		t.Fatal("detail should be closed")
	}
	// restoreFocus 标记为真；调用回焦不 panic（无 hits 时 target=-1 保持）。
	if !d.sqlHistory.restoreFocus {
		t.Fatal("restoreFocus flag not set")
	}
	d.restoreSQLHistoryFocus()
	if d.sqlHistory.restoreFocus {
		t.Fatal("restoreFocus should clear after restore")
	}
	// 直接 open（非帧索引）也可用。
	d.sqlHistoryOpen(historyEntry{time: "t", target: "g", module: "SQL", status: statusDone})
	if !d.sqlHistory.detailOpen || d.sqlHistory.detail.target != "g" {
		t.Fatal("direct open failed")
	}
}

func TestSQLHistoryDetailWindowActions(t *testing.T) {
	d := makeAnchorWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.paintHover = &hoverState{}
	d.app.history = d1Hist().app.history
	session := d.app.currentSession()
	session.view.resultTab = resultTabHistory
	dc, release := v8MemoryDC(t)
	defer release()
	rect := wapi.RECT{Right: 1000, Bottom: 720}
	paint := func() { d.paintFrame(dc, rect, false) }
	findFocus := func(kind string, index int) (int, hitRegion) {
		t.Helper()
		for i := 0; i < d.hits.focusCount(); i++ {
			hit, _ := d.hits.focusRect(i)
			if hit.action.kind == kind && hit.action.n == index {
				return i, hit
			}
		}
		t.Fatalf("missing focus action %s/%d", kind, index)
		return -1, hitRegion{}
	}
	click := func(hit hitRegion) {
		x, y := (hit.rect.Left+hit.rect.Right)/2, (hit.rect.Top+hit.rect.Bottom)/2
		d.onMouseUp(uintptr(uint16(x)) | uintptr(uint16(y))<<16)
	}

	paint()
	_, source := findFocus("sql-histrow", 1)
	original := d.app.history[1]
	d.app.history = append([]historyEntry{{title: "插入记录", module: "SQL"}}, d.app.history...)
	click(source)
	if !d.sqlHistory.detailOpen || d.sqlHistory.detail != original {
		t.Fatal("history click must open the record from the painted frame")
	}
	paint()
	closeIndex, closeHit := findFocus("hist-detail-close", 0)
	if d.focusIndex != closeIndex || !inside(d.layout.results, closeHit.rect.Left, closeHit.rect.Top) {
		t.Fatal("the close button must be focused and inside the result area")
	}
	if !d.onKeyDown(vkEscape) || d.sqlHistory.detailOpen {
		t.Fatal("Esc did not close SQL history")
	}

	paint()
	originalIndex, _ := findFocus("sql-histrow", 2)
	if d.focusIndex != originalIndex || !d.onKeyDown(vkReturn) || d.sqlHistory.detail != original {
		t.Fatal("history focus or keyboard activation did not return to the original record")
	}
	paint()
	_, closeHit = findFocus("hist-detail-close", 0)
	click(closeHit)
	if d.sqlHistory.detailOpen {
		t.Fatal("the close button did not dismiss SQL history")
	}
	paint()
	d.onKeyDown(vkReturn)
	d.dispatch(act("restab", "", 1))
	if d.sqlHistory.detailOpen || d.sqlHistoryVisible() {
		t.Fatal("SQL history detail survived a result-tab change")
	}
}
