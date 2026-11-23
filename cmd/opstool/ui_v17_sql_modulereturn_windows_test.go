package main

// ui_v17_sql_modulereturn_windows_test.go · night-v17 D9: 跨模块返回 SQL 的焦点与编辑连续性。
//
// 参考 DevTools R05/R07。驱动既有入口 switchModule / activateSession / saveSessionView（不改共享）：
// 从 SQL 切到 API/资产再切回，核对模块状态、会话草稿/光标/选区在离开-返回间保持、返回后活动
// SQL 会话正确；离开时不携带旧焦点（focusAfterPaint 复位），返回 SQL 显示当前会话面板。

import "testing"

func d9Window() (*nativeWindow, *session) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.text = "SELECT 中文, \"列\" FROM t;"
	s.cursor = 9
	s.view.selected = 4
	s.view.page = 2
	return d, s
}

// 离开-返回模块：会话草稿/光标/选区/分页保持；模块正确；返回 SQL。
func TestD9ModuleRoundTripKeepsEditor(t *testing.T) {
	d, s := d9Window()
	wantText, wantCursor, wantSel, wantPage := s.text, s.cursor, s.view.selected, s.view.page

	d.switchModule(moduleAPI)
	if d.app.module != moduleAPI {
		t.Fatalf("switch to API failed")
	}
	if d.focusAfterPaint.kind != "" {
		t.Fatalf("focusAfterPaint not cleared on leave")
	}
	// 会话在其它模块期间不应被改动。
	if s.text != wantText || s.cursor != wantCursor || s.view.selected != wantSel || s.view.page != wantPage {
		t.Fatalf("session mutated while in API module")
	}

	d.switchModule(moduleSQL)
	if d.app.module != moduleSQL {
		t.Fatalf("switch back SQL failed")
	}
	if d.app.currentSession() != s {
		t.Fatalf("active SQL session changed")
	}
	if s.text != wantText || s.cursor != wantCursor || s.view.selected != wantSel || s.view.page != wantPage {
		t.Fatalf("editor continuity lost after module round trip")
	}
}

// 离开 SQL 时清理临时交互态（查找/连接下拉/焦点），返回不复活旧焦点。
func TestD9LeaveClearsTransientFocus(t *testing.T) {
	d, _ := d9Window()
	d.find = findState{open: true, query: "x"}
	d.connPicker = connPickerState{open: true}
	d.focusAfterPaint = act("export", "", 0)
	d.switchModule(moduleAssets)
	if d.find.open {
		t.Fatalf("find not finished on leave")
	}
	if d.connPicker.open {
		t.Fatalf("connPicker not cleared on leave")
	}
	if d.focusAfterPaint.kind != "" {
		t.Fatalf("stale focusAfterPaint survived leave")
	}
}

// 返回 SQL 后通过鼠标重新激活同一会话（activateSession）保持视图；切换到另一会话再回来保留各自草稿。
func TestD9ReturnActivateKeepsPerSessionDraft(t *testing.T) {
	d, s0 := d9Window()
	// 加第二个 SQL 会话。
	s1 := &session{id: 99, name: "b.sql", text: "SELECT 2;", cursor: 2, view: defaultView()}
	d.app.sessions = append(d.app.sessions, s1)
	d.switchModule(moduleAPI)
	d.switchModule(moduleSQL)
	// 鼠标激活新会话（末位）再回会话 0（s0 为原 current，索引为 app 中其实际位置）。
	idx1 := len(d.app.sessions) - 1
	s0idx := -1
	for i, ss := range d.app.sessions {
		if ss == s0 {
			s0idx = i
		}
	}
	d.activateSession(idx1)
	if d.app.currentSession() != s1 || s1.text != "SELECT 2;" || s1.cursor != 2 {
		t.Fatalf("session 1 draft not kept")
	}
	d.activateSession(s0idx)
	if d.app.currentSession() != s0 || s0.text != "SELECT 中文, \"列\" FROM t;" || s0.cursor != 9 {
		t.Fatalf("session 0 draft not kept after return")
	}
}

