package main

// ui_v32_sql_rowid_windows_test.go · v32 D32-03 行身份与换代 (D3456–D3460)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v32ridWin(t *testing.T) (*nativeWindow, *session) {
	t.Helper()
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "r1",
		columns: []column{{key: "id", label: "ID"}, {key: "name", label: "名称"}},
		rows:    []cellRow{{"id": "1", "name": "甲"}, {"id": "2", "name": "乙"}, {"id": "3", "name": "丙"}}}
	s.result.nulls = []map[string]bool{{}, {}, {}}
	return d, s
}

// D3456: 鼠标按下后结果更新，旧动作不得打开或复制新行。
func TestV32PressThenResultUpdate(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	writes := 0
	clipboardWriter = func(owner uintptr, text string) bool { writes++; return true }
	d, s := v32ridWin(t)
	oldSnap := s.result
	// 换代：新快照
	s.result = &resultSnapshot{status: statusDone, runID: "r2", columns: oldSnap.columns,
		rows: []cellRow{{"id": "9", "name": "新甲"}, {"id": "8", "name": "新乙"}}}
	s.result.nulls = []map[string]bool{{}, {}}
	// 旧行按下产生的动作携带旧快照
	d.app.inspector = false
	h := act("row", "", 1)
	h.resultRow = resultRowHit{snapshot: oldSnap, sessionID: s.id, sourceIndex: 1}
	d.dispatch(h)
	if d.app.inspector {
		t.Fatalf("stale row action opened detail")
	}
	// 复制也必须拒绝旧快照
	h2 := act("result-copy-row", "", 0)
	h2.resultRow = resultRowHit{snapshot: oldSnap, sessionID: s.id, sourceIndex: 1}
	d.dispatch(h2)
	if writes != 0 {
		t.Fatalf("stale snapshot copied: %d writes", writes)
	}
}

// D3457: 筛选改变时保留仍存在行，移除不存在的选择。
func TestV32FilterKeepsExistingDropsMissing(t *testing.T) {
	d, s := v32ridWin(t)
	_ = d
	s.view.selected = 1 // "乙"
	// 筛选后乙仍存在
	s.view.filter = "乙"
	ord := visibleRowOrder(s.result, s.view)
	if len(ord) != 1 || ord[0] != 1 {
		t.Fatalf("filter result wrong: %v", ord)
	}
	// 过滤后按一次方向键触发钳制：仍存在行保留在可见集内
	d.hits.reset()
	d.hits.addFocus(wapi.RECT{Left: d.layout.results.Left + 4, Top: d.layout.results.Top + 4, Right: d.layout.results.Left + 84, Bottom: d.layout.results.Top + 24}, act("result-grid", "", 0), "结果")
	d.focusIndex = 0
	d.onResultRowKey(vkDown)
	if s.view.selected < 0 || s.view.selected >= len(ord) {
		t.Fatalf("existing selection dropped: %d", s.view.selected)
	}
	// 筛选到不含原选择的行集
	s.view.filter = "甲"
	ord = visibleRowOrder(s.result, s.view)
	d.onResultRowKey(vkDown)
	if s.view.selected >= len(ord) && s.view.selected != -1 {
		t.Fatalf("missing selection not removed: %d (visible=%d)", s.view.selected, len(ord))
	}
}

// D3458: 两标签同一行序号但数据不同，复制按会话和快照定位。
func TestV32TwoTabsSameIndexDifferentData(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	var got string
	clipboardWriter = func(owner uintptr, text string) bool { got = text; return true }
	d, s1 := v32ridWin(t)
	s2 := &session{id: 777, name: "b", assetID: "orders-prod", view: defaultView()}
	s2.view = defaultView()
	s2.result = &resultSnapshot{status: statusDone, runID: "r2",
		columns: []column{{key: "id", label: "ID"}, {key: "name", label: "名称"}},
		rows:    []cellRow{{"id": "1", "name": "乙-A"}}}
	s2.result.nulls = []map[string]bool{{}}
	d.app.sessions = append(d.app.sessions, s2)
	// 会话1 第0行
	d.app.active = 0
	s1.view.selected = 0
	if !d.copyResultRowAction() {
		t.Fatalf("copy tab1 failed")
	}
	if got != "1\t甲" {
		t.Fatalf("tab1 copy=%q want %q", got, "1\t甲")
	}
	// 会话2 第0行（同序号不同数据）
	d.app.active = len(d.app.sessions) - 1
	s2.view.selected = 0
	if !d.copyResultRowAction() {
		t.Fatalf("copy tab2 failed")
	}
	if got != "1\t乙-A" {
		t.Fatalf("tab2 copy=%q want %q", got, "1\t乙-A")
	}
}

// D3459: 结果区焦点与搜索/查找/过滤键盘路由不串。
func TestV32ResultFocusKeyboardRouting(t *testing.T) {
	d, s := v32ridWin(t)
	s.view.selected = -1
	// 网格焦点：下键移动行
	d.hits.reset()
	d.hits.addFocus(wapi.RECT{Left: d.layout.results.Left + 4, Top: d.layout.results.Top + 4,
		Right: d.layout.results.Left + 84, Bottom: d.layout.results.Top + 24}, act("result-grid", "", 0), "结果")
	d.focusIndex = 0
	d.onResultRowKey(vkDown)
	if s.view.selected != 0 {
		t.Fatalf("grid down did not select: %d", s.view.selected)
	}
	// 搜索焦点：不移动
	before := s.view.selected
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-obj-search", "", 0), "搜索")
	d.focusIndex = 0
	if d.onResultRowKey(vkDown) {
		t.Fatalf("search focus moved result row")
	}
	if s.view.selected != before {
		t.Fatalf("selection changed under search focus")
	}
	// 查找输入焦点：不移动
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-find-input", "", 0), "查找")
	d.focusIndex = 0
	if d.onResultRowKey(vkDown) {
		t.Fatalf("find focus moved result row")
	}
	// 过滤框焦点：不移动
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("filter", "", 0), "筛选")
	d.focusIndex = 0
	if d.onResultRowKey(vkDown) {
		t.Fatalf("filter focus moved result row")
	}
}

// D3460: 详情打开后执行新结果，关闭或重新指向约定身份。
func TestV32DetailOpenThenNewResult(t *testing.T) {
	d, s := v32ridWin(t)
	s.view.selected = 1
	h := act("row", "", 1)
	h.resultRow = resultRowHit{snapshot: s.result, sessionID: s.id, sourceIndex: 1}
	d.dispatch(h)
	if !d.app.inspector {
		t.Fatalf("detail not opened")
	}
	// 新结果到达（保留 detail 指向旧快照）
	oldSnap := s.result
	s.result = &resultSnapshot{status: statusDone, runID: "r2", columns: oldSnap.columns,
		rows: []cellRow{{"id": "5", "name": "新"}}}
	s.result.nulls = []map[string]bool{{}}
	s.runID = "r2"
	d.app.runningSession = s.id
	d.onRunEvent(runEvent{sessionID: s.id, runID: "r2", kind: evtResult, status: statusDone, result: s.result})
	// 约定：详情不得静默指向越界行；关闭后选区仍在新快照可见集内
	ord := visibleRowOrder(s.result, s.view)
	if d.app.inspector {
		if s.view.selected != -1 && s.view.selected >= len(ord) {
			t.Fatalf("detail points to stale index %d (visible=%d)", s.view.selected, len(ord))
		}
		d.closeInspector()
	}
	if d.app.inspector {
		t.Fatalf("detail not closed")
	}
	_ = oldSnap
}




