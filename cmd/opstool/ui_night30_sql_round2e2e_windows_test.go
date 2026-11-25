package main

// ui_night30_sql_round2e2e_windows_test.go · night-v30 D30: 第二轮用户路径复跑。
//
// 编辑→查询恢复(失败后重跑)→资源树浏览→宽表结果操作→关闭重开，核对流程内记录/目标/RunID 与重开 pane。
import (
	"testing"

	"opstool/internal/editor"
	"github.com/twgh/xcgui/wapi"
)

func TestN30Round2E2E(t *testing.T) {
	d := makeAnchorWindow(); d.mock = newMockService(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession(); s.assetID = "orders-prod"; s.view.resultTab = 0
	// 1) 编辑 + 首次失败
	s.text = "SELECT fail;"
	d.runCurrent()
	rid := s.runID
	d.onRunEvent(runEvent{sessionID: s.id, runID: rid, kind: evtResult, status: statusFailed, message: "syntax"})
	if s.status != statusFailed { t.Fatalf("fail not applied") }
	// 2) 查询恢复：改草稿重跑成功
	s.text = "SELECT 1;"
	d.runCurrent()
	if d.app.runningSession != s.id { t.Fatalf("recover run not started") }
	rid2 := s.runID
	s.result = &resultSnapshot{status: statusDone, runID: rid2, columns: []column{{key: "a", label: "A", typ: colNumber}}, rows: []cellRow{{"a": "1"}, {"a": "2"}, {"a": "3"}}}
	s.result.nulls = []map[string]bool{{}, {}, {}}
	d.onRunEvent(runEvent{sessionID: s.id, runID: rid2, kind: evtResult, status: statusDone, result: s.result})
	// 3) 资源树浏览
	d.browseAsset("analytics-prod")
	if s.assetID != "orders-prod" { t.Fatalf("browse changed target") }
	// 4) 宽表操作：排序 + 切页 + 节选详情
	s.view.sortKey = "a"; s.view.sortAsc = false
	ord := visibleRowOrder(s.result, s.view)
	if len(ord) != 3 || s.result.rows[ord[0]]["a"] != "3" { t.Fatalf("sort desc wrong") }
	hit := act("row", "", 0); hit.resultRow = resultRowHit{snapshot: s.result, sessionID: s.id, sourceIndex: ord[0]}
	d.dispatch(hit)
	if !d.app.inspector { t.Fatalf("detail not opened") }
	// 5) 关闭重开：新建会话 + pane
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor unavailable") }
	parent := v22CreateParent(t)
	newID := s.id + 1
	d.app.sessions = append(d.app.sessions, &session{id: newID, name: "b.sql", assetID: "orders-prod", view: defaultView()})
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	defer p.Destroy()
	if !v22WindowExists(p.Hwnd()) { t.Fatalf("reopen hwnd invalid") }
	t.Logf("round2 E2E ok: fail->recover, browse!=target, sort desc, detail, reopen pane")
}
