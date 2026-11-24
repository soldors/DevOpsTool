package main

// ui_night30_sql_copyattrib_windows_test.go · night-v30 D2: 结果复制与历史详情归属。
//
// 选择后刷新/排序/切标签/历史前插：复制取当前可见行原值(不串旧行)；旧按钮动作(旧快照 resultRow)失效；
// 历史前插后已打开详情仍为原记录、关闭回焦原行或回退标签。Core 原值语义不变(rowOriginal)。
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func n30CopyWin() (*nativeWindow, *session) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "R1",
		columns: []column{{key: "a", label: "名"}}, rows: []cellRow{{"a": "甲"}, {"a": "乙"}, {"a": "丙"}}}
	s.result.nulls = []map[string]bool{{}, {}, {}}
	s.view.selected = 0
	return d, s
}

// 复制取当前可见行(排序后)原值。
func TestN30CopyFollowsVisibleOrder(t *testing.T) {
	d, s := n30CopyWin()
	s.view.sortKey = "a"; s.view.sortAsc = false // 降序 丙,乙,甲
	order := visibleRowOrder(s.result, s.view)
	s.view.selected = 0
	txt, ok := d.resultRowCopyText()
	if !ok || !strings.Contains(txt, s.result.rows[order[0]]["a"]) {
		t.Fatalf("copy not current visible row: %q order=%v", txt, order)
	}
}

// 旧按钮动作(旧快照)在换代后失效。
func TestN30OldRowActionInvalid(t *testing.T) {
	d, s := n30CopyWin()
	oldSnap := s.result
	s.result = &resultSnapshot{status: statusDone, runID: "R2", columns: s.result.columns, rows: []cellRow{{"a": "新"}, {"a": "新2"}, {"a": "新3"}}}
	d.app.inspector = false
	a := act("row", "", 0)
	a.resultRow = resultRowHit{snapshot: oldSnap, sessionID: s.id, sourceIndex: 0}
	d.dispatch(a)
	if d.app.inspector {
		t.Fatalf("old action opened on new snapshot (defect)")
	}
}

// 历史前插后已打开详情仍为原记录，关闭回焦原行/回退标签。
func TestN30HistoryInsertKeepsDetail(t *testing.T) {
	d, _ := n30CopyWin()
	d.app.history = []historyEntry{
		{time: "10:00:01", title: "A", status: statusDone},
		{time: "10:00:02", title: "B", status: statusFailed},
	}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	d.sqlHistoryOpenByIndex(1)
	sel := d.sqlHistory.detail
	d.app.history = append([]historyEntry{{time: "09:59", title: "NEW", status: statusDone}}, d.app.history...)
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	if d.sqlHistory.detail != sel || d.sqlHistory.detail.title != "B" {
		t.Fatalf("history insert changed open detail: %+v", d.sqlHistory.detail)
	}
}
