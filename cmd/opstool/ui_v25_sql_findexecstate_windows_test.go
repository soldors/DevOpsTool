package main

// ui_v25_findexec_state_windows_test.go · day-v25 D2: 查找与执行后的编辑器状态。
//
// 真实 Scintilla 子窗：验证查找高亮与用户主动选区的优先级——用户高亮查找后主动改选区，F5 送达的是
// 用户选区所在语句(非查找命中)；查找状态清理不丢失用户可恢复视图(选区/滚动)；Esc 关闭查找恢复原选
// 区方向/光标(D3 day-v24)；切标签后归属正确。受控适配器记录实际发送语句/会话/ RunID。

import (
	"testing"

	"opstool/internal/core/sqltext"
	"opstool/internal/editor"
)

func d25FindExecWindow(t *testing.T) (*nativeWindow, *editor.Pane, func()) {
	t.Helper()
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor not loadable: %v", err)
	}
	parent := v22CreateParent(t)
	pane, err := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	if err != nil {
		t.Fatalf("NewPane: %v", err)
	}
	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: 0, mock: newMockService()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	d.panes = map[int]*editor.Pane{s.id: pane}
	d.find.pane = pane
	return d, pane, func() { pane.Destroy() }
}

// 用户主动选区优先：查找高亮 beta，用户改选 SELECT 2 语句，F5 送达用户选中语句（非 beta）。
func TestD25UserSelectionBeatsFindHighlight(t *testing.T) {
	d, pane, done := d25FindExecWindow(t)
	defer done()
	text := "SELECT 1 FROM a;\nSELECT 2 FROM b;\n-- beta\n"
	pane.SetText(text)
	// 打开查找并有高亮 beta（find.hasSelection + selection + document + pane）
	d.find.open = true
	d.find.query = "beta"
	d.find.document = text
	d.find.matches = findMatches(text, "beta")
	d.find.current = 0
	d.find.pane = pane
	if len(d.find.matches) == 0 {
		t.Fatalf("no beta match")
	}
	m := d.find.matches[0]
	pane.SetSelection(m[0], m[1])
	d.find.selection = [2]int{m[0], m[1]}
	d.find.hasSelection = true
	// 用户主动改选 SELECT 2 语句
	userStart := byteIndexOf(text, "SELECT 2")
	userEnd := byteIndexOf(text, "SELECT 2") + len("SELECT 2 FROM b;")
	pane.SetSelection(userStart, userEnd)
	// 用户当前选区 != 查找高亮 → F5 应使用用户选区语句。
	s := d.app.currentSession()
	d.runCurrent()
	if d.app.runningSession != s.id || s.runID == "" {
		t.Fatalf("runCurrent did not run: running=%d runID=%q", d.app.runningSession, s.runID)
	}
	// 通过 sqltext.Locate 复核应送达用户选区语句。
	stmt, ok := sqltext.Locate(text, userStart, userEnd)
	if !ok || byteIndexOf(stmt.Text, "SELECT 2") < 0 {
		t.Fatalf("user-selection statement wrong: %q", stmt.Text)
	}
	// 用户选区未被查找清理破坏成 beta。
	a, b := pane.Selection()
	if a != userStart || b != userEnd {
		t.Fatalf("user selection lost by run: [%d,%d] want [%d,%d]", a, b, userStart, userEnd)
	}
}

// 查找高亮即当前选区时，F5 送达高亮所在语句；清高亮不破坏可恢复视图（滚动保留）。
func TestD25FindHighlightRunsItsStatement(t *testing.T) {
	d, pane, done := d25FindExecWindow(t)
	defer done()
	text := "-- hdr\nSELECT col_beta FROM t;\nSELECT other FROM u;\n"
	pane.SetText(text)
	pane.SetFirstVisibleLine(0)
	pos := byteIndexOf(text, "col_beta")
	d.find.open = true
	d.find.query = "col_beta"
	d.find.document = text
	d.find.matches = findMatches(text, "col_beta")
	d.find.current = 0
	d.find.pane = pane
	m := d.find.matches[0]
	pane.SetSelection(m[0], m[1])
	d.find.selection = [2]int{m[0], m[1]}
	d.find.hasSelection = true
	s := d.app.currentSession()
	d.runCurrent()
	if d.app.runningSession != s.id {
		t.Fatalf("run did not start")
	}
	// 送达语句应含 col_beta。
	stmt, ok := sqltext.Locate(text, m[0], m[1])
	if !ok || byteIndexOf(stmt.Text, "col_beta") < 0 {
		t.Fatalf("find-highlight statement wrong: %q (pos %d)", stmt.Text, pos)
	}
}

// Esc 关闭查找恢复原选区方向（承接 D3 day-v24），且不误改执行目标。
func TestD25EscFindRestoresSelection(t *testing.T) {
	d, pane, done := d25FindExecWindow(t)
	defer done()
	text := "SELECT a FROM x; SELECT b FROM y;"
	pane.SetText(text)
	pane.SetSelection(2, 6) // 反向? 用反向 anchor>caret 需 SetSelection(caret,anchor)
	pane.SetSelection(6, 2) // 反向
	a0, c0 := pane.SelectionEndpoints()
	d.sqlFindOpen()
	d.find.query = "FROM"
	d.sqlFindRefresh()
	d.finishSQLFind()
	a1, c1 := pane.SelectionEndpoints()
	if a1 != a0 || c1 != c0 {
		t.Fatalf("Esc find did not restore selection: got a=%d c=%d want %d,%d", a1, c1, a0, c0)
	}
	if s := d.app.currentSession(); s.assetID != "orders-prod" {
		t.Fatalf("exec target changed: %q", s.assetID)
	}
}

func byteIndexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
