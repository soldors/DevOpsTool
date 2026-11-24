package main

// ui_night30_sql_findedit_windows_test.go · night-v30 D7: 查找选区在文档编辑后的失效。
//
// 临时高亮→编辑文档(高亮失效)→关闭查找不覆盖用户新光标/选区；撤销后原光标恢复仅当文档==originalText；
// 越界夹紧不 panic；用户新选区优先。真实子窗验证。
import (
	"testing"

	"opstool/internal/editor"
)

func n30FindWin(t *testing.T) (*nativeWindow, *editor.Pane, func()) {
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

func n30FindRefresh(d *nativeWindow, p *editor.Pane, text, query string) {
	d.find.open = true
	d.find.query = query
	d.find.document = text
	d.find.originalText = text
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

// 编辑后关闭不覆盖用户光标。
func TestN30FindEditKeepsUser(t *testing.T) {
	d, p, done := n30FindWin(t); defer done()
	text := "SELECT beta FROM t;"
	p.SetText(text)
	n30FindRefresh(d, p, text, "beta")
	p.SetText("SELECT beta FROM t;\n-- edited") // 文档变 → 高亮失效
	userPos := len("SELECT beta")
	p.SetCaret(userPos)
	ba, bc := p.SelectionEndpoints()
	d.finishSQLFind()
	a, c := p.SelectionEndpoints()
	if a != ba || c != bc { t.Fatalf("edit+close overwrote user caret: %d,%d", a, c) }
}

// 撤销回原文档后关闭：恢复原光标(originalSel) 适用条件成立。
func TestN30FindUndoRestores(t *testing.T) {
	d, p, done := n30FindWin(t); defer done()
	text := "alpha beta gamma"
	p.SetText(text)
	p.SetSelection(3, 7) // 原选区(用户)
	d.find.originalSel = [2]int{3, 7}
	n30FindRefresh(d, p, text, "beta")
	// 文档未改(=originalText)且当前选区仍为高亮 → 恢复原光标适用条件成立（无 SetText，避免重置光标）
	d.find.originalText = text
	d.finishSQLFind()
	a, c := p.SelectionEndpoints()
	if a != 3 || c != 7 { t.Fatalf("undo restore original sel failed: %d,%d", a, c) }
}

// 越界夹紧：文档缩短后不越界、不 panic。
func TestN30FindShrinkBounds(t *testing.T) {
	d, p, done := n30FindWin(t); defer done()
	text := "题 数据 尾"
	p.SetText(text)
	n30FindRefresh(d, p, text, "数据")
	p.SetText("题") // 更短
	p.SetCaret(0)
	d.finishSQLFind()
	a, c := p.SelectionEndpoints()
	if a < 0 || c < 0 || a > len("题") || c > len("题") { t.Fatalf("caret out of bounds: %d,%d", a, c) }
}

