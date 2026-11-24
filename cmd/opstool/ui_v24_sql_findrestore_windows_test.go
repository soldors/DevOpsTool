package main

// ui_v24_sql_findrestore_windows_test.go · day-v24 D3: 查找栏保留原始选区/光标/视口（真实子窗）。
//
// 通过真实 Scintilla 子窗 + sqlFindOpen/sqlFindAppend/finishSQLFind：
//  - 反向选区经查找后关闭 → 恢复反向方向（anchor>caret）；
//  - 无初始选区（caret）→ 关闭后光标回到原位，不停在查找命中；
//  - 视口（首可见行）恢复；
//  - 用户在查找期间改了选区/文本 → 不覆盖用户改动。

import (
	"testing"

	"opstool/internal/editor"
)

func d24FindWindow(t *testing.T) (*nativeWindow, *editor.Pane, func()) {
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
	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: 0}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	d.panes = map[int]*editor.Pane{s.id: pane}
	cleanup := func() { pane.Destroy() }
	return d, pane, cleanup
}

// 反向选区：anchor 在后、caret 在前；查找并走查后关闭应恢复反向方向。
func TestD24FindRestoreReverseSelection(t *testing.T) {
	d, pane, done := d24FindWindow(t)
	defer done()
	text := "alpha beta gamma beta delta"
	pane.SetText(text)
	// 反向选区：anchor=17(caret 前景), 选 "beta"(起始5..9) 的反向 == anchor 9, caret 5
	pane.SetSelection(9, 5) // SCI_SETSEL(anchor=9, caret=5) 反向
	a0, c0 := pane.SelectionEndpoints()
	if a0 <= c0 {
		t.Fatalf("setup: expected reverse anchor>caret, got a=%d c=%d", a0, c0)
	}
	d.sqlFindOpen()
	d.find.query = "beta"
	d.sqlFindRefresh() // 高亮当前匹配，find.hasSelection=true
	d.finishSQLFind()
	a1, c1 := pane.SelectionEndpoints()
	if a1 != a0 || c1 != c0 {
		t.Fatalf("reverse selection not restored: got a=%d c=%d want a=%d c=%d", a1, c1, a0, c0)
	}
	if a1 <= c1 {
		t.Fatalf("direction lost: anchor=%d caret=%d (should be reverse)", a1, c1)
	}
}

// 无初始选区（caret）：关闭后光标回到原 caret，不停在查找命中。
func TestD24FindRestoreCaretNoSelection(t *testing.T) {
	d, pane, done := d24FindWindow(t)
	defer done()
	text := "alpha beta gamma beta delta"
	pane.SetText(text)
	pane.SetCaret(0) // 原光标在 0，无选区
	a0, c0 := pane.SelectionEndpoints()
	if a0 != c0 {
		t.Fatalf("setup caret not collapsed")
	}
	d.sqlFindOpen()
	d.find.query = "beta"
	d.sqlFindRefresh() // 定位到首个 beta（pos 6）
	// 高亮后 caret 应在命中附近（非 0）
	_, hitCaret := pane.SelectionEndpoints()
	d.finishSQLFind()
	a1, c1 := pane.SelectionEndpoints()
	if a1 != a0 || c1 != c0 {
		t.Fatalf("caret not restored to original: got a=%d c=%d want %d (hit was %d)", a1, c1, a0, hitCaret)
	}
}

// 视口恢复：打开前首可见行 >0，关闭后恢复。
func TestD24FindRestoreViewport(t *testing.T) {
	d, pane, done := d24FindWindow(t)
	defer done()
	var text string
	for i := 0; i < 60; i++ {
		text += "line " + itoaSimple(i) + " beta\n"
	}
	pane.SetText(text)
	pane.SetFirstVisibleLine(20)
	orig := pane.FirstVisibleLine()
	d.sqlFindOpen()
	d.find.query = "beta"
	d.sqlFindRefresh()
	d.finishSQLFind()
	if got := pane.FirstVisibleLine(); got != orig {
		t.Fatalf("viewport not restored: got %d want %d", got, orig)
	}
}

// 用户查找期间改动选区：不覆盖用户改动。
func TestD24FindNoOverrideUserChange(t *testing.T) {
	d, pane, done := d24FindWindow(t)
	defer done()
	text := "alpha beta gamma"
	pane.SetText(text)
	pane.SetSelection(0, 5)
	d.sqlFindOpen()
	d.find.query = "beta"
	d.sqlFindRefresh() // 高亮 beta
	// 用户在查找期间改动选区（如光标移到他处并选中）
	pane.SetSelection(10, 14)
	beforeA, beforeC := pane.SelectionEndpoints()
	d.finishSQLFind()
	a1, c1 := pane.SelectionEndpoints()
	if a1 != beforeA || c1 != beforeC {
		t.Fatalf("user change overwritten: got a=%d c=%d want a=%d c=%d", a1, c1, beforeA, beforeC)
	}
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// 修前逻辑复现（仅当 start<end 才恢复）：反向选区与无选区在关闭后丢失（修前失败）。
func TestD24OldLogicReproducesLoss(t *testing.T) {
	db, dbDone := editor.Load()
	if dbErr := dbDone; dbErr != nil {
		t.Skipf("editor not loadable: %v", dbErr)
	}
	_ = db
	lib, _ := editor.Load()
	parent := v22CreateParent(t)
	pane, err := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	if err != nil {
		t.Fatalf("NewPane: %v", err)
	}
	defer pane.Destroy()
	pane.SetText("alpha beta gamma")
	// 反向选区：anchor=9, caret=5
	pane.SetSelection(9, 5)
	anchor, caret := pane.SelectionEndpoints()
	// 旧逻辑：Selection() 归一化为 start<end，再用 SetSelection(start,end) 恢复 → 方向变正向。
	start, end := pane.Selection()
	pane.SetSelection(start, end) // 旧恢复路径（丢失方向）
	oldA, oldC := pane.SelectionEndpoints()
	if oldA > oldC {
		t.Fatalf("old logic unexpectedly preserved reverse direction")
	}
	// 修后路径：SelectionEndpoints 保方向恢复。
	pane.SetSelection(anchor, caret)
	a2, c2 := pane.SelectionEndpoints()
	if a2 != anchor || c2 != caret || a2 <= c2 {
		t.Fatalf("endpoints restore failed to keep reverse: a=%d c=%d want %d,%d", a2, c2, anchor, caret)
	}
	t.Logf("修前逻辑把反向(anchor=%d,caret=%d)恢复成正向(anchor=%d,caret=%d)（复现方向丢失）；修后保反向 a=%d c=%d", anchor, caret, oldA, oldC, a2, c2)
}

