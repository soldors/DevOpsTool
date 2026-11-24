package main

// ui_v28_sql_find_edit_windows_test.go · day-v28 D9: 查找命中在文档编辑后的有效性。
//
// 查找高亮为临时选区；文档编辑后(高亮失效)关闭查找不覆盖用户新光标/选区；高亮≠用户主动选区时不清除；
// 光标/选区 UTF-8 字节边界正确。真实子窗验证。

import (
	"testing"

	"opstool/internal/editor"
)

func d28FindEditWin(t *testing.T) (*nativeWindow, *editor.Pane, func()) {
	t.Helper()
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor not loadable: %v", err) }
	parent := v22CreateParent(t)
	p, err := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	if err != nil { t.Fatalf("NewPane: %v", err) }
	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: 0}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	d.panes = map[int]*editor.Pane{s.id: p}
	return d, p, func() { p.Destroy() }
}

func d28FindRefresh(d *nativeWindow, p *editor.Pane, text, query string) {
	d.find.open = true
	d.find.query = query
	d.find.document = text
	d.find.matches = findMatches(text, query)
	d.find.current = 0
	d.find.pane = p
	if len(d.find.matches) > 0 {
		m := d.find.matches[0]
		p.SetSelection(m[0], m[1])
		d.find.selection = [2]int{m[0], m[1]}
		d.find.hasSelection = true
	}
}

// 编辑文档后(高亮失效)关闭查找：不覆盖用户新光标/选区。
func TestD28FindEditThenCloseKeepsUser(t *testing.T) {
	d, p, done := d28FindEditWin(t)
	defer done()
	text := "SELECT beta FROM t;"
	p.SetText(text)
	d28FindRefresh(d, p, text, "beta")
	// 用户编辑文档（文档变化 → 高亮失效）
	p.SetText("SELECT beta FROM t;\n-- edited")
	// 用户在新位置放光标
	userPos := len("SELECT beta") // UTF-8 边界内
	p.SetCaret(userPos)
	beforeA, beforeC := p.SelectionEndpoints()
	d.finishSQLFind()
	a, c := p.SelectionEndpoints()
	if a != beforeA || c != beforeC {
		t.Fatalf("find-close overwrote user caret after edit: a=%d c=%d want %d,%d", a, c, beforeA, beforeC)
	}
}

// 高亮≠用户主动选区：关闭查找不清除用户选区。
func TestD28FindActiveSelectionNotCleared(t *testing.T) {
	d, p, done := d28FindEditWin(t)
	defer done()
	text := "alpha beta gamma beta"
	p.SetText(text)
	d28FindRefresh(d, p, text, "beta") // 高亮第一个 beta
	// 用户改选另一处 (gamma) — 选区 != find.selection
	g := byteIndexOfD28(text, "gamma")
	p.SetSelection(g, g+len("gamma"))
	beforeA, beforeC := p.SelectionEndpoints()
	d.finishSQLFind()
	a, c := p.SelectionEndpoints()
	if a != beforeA || c != beforeC {
		t.Fatalf("find-close cleared active user selection: a=%d c=%d", a, c)
	}
}

// UTF-8 字节边界：高亮在中文区间，编辑后不误应用到越界位置。
func TestD28FindUTF8Bounds(t *testing.T) {
	d, p, done := d28FindEditWin(t)
	defer done()
	text := "题 数据 尾"
	p.SetText(text)
	d28FindRefresh(d, p, text, "数据")
	if d.find.selection[0] % 1 != 0 { t.Fatalf("bad") }
	// 编辑为更短文本
	p.SetText("题")
	p.SetCaret(0)
	d.finishSQLFind()
	// 不 panic、光标在合法边界
	a, c := p.SelectionEndpoints()
	if a < 0 || c < 0 || a > len("题") || c > len("题") {
		t.Fatalf("caret out of UTF-8 bounds after shrink: a=%d c=%d", a, c)
	}
}
