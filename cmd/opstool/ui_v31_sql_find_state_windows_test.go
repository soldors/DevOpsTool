package main

// ui_v31_sql_find_state_windows_test.go · v31 D31-02 查找与光标语句 组3 (D3161–D3165)
import (
	"testing"

	"opstool/internal/editor"
)

func v31FindPane(t *testing.T, text string) (*nativeWindow, *editor.Pane, func()) {
	t.Helper()
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor: %v", err) }
	parent := v22CreateParent(t)
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	p.SetText(text)
	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: 0}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	d.panes = map[int]*editor.Pane{s.id: p}
	d.find.pane = p
	return d, p, func() { p.Destroy() }
}

func v31FindSet(d *nativeWindow, p *editor.Pane, text, q string) {
	d.find.open = true; d.find.query = q; d.find.document = text; d.find.originalText = text
	d.find.matches = findMatches(text, q); d.find.current = 0; d.find.pane = p
	if len(d.find.matches) > 0 { m := d.find.matches[0]; p.SetSelection(m[0], m[1]); d.find.selection = [2]int{m[0], m[1]}; d.find.hasSelection = true }
}

// D3161: Ctrl+F 打开时保存原光标(sqlFindOpen 保存 anchor/caret)。
func TestV31FindOpenSavesCursor(t *testing.T) {
	d, p, done := v31FindPane(t, "hello world"); defer done()
	p.SetSelection(3, 3)
	d.sqlFindOpen()
	if d.find.originalSel != [2]int{3, 3} { t.Fatalf("original cursor not saved: %v", d.find.originalSel) }
}

// D3162: 中文多次匹配下一个(findMatches 数量 + 顺序)。
func TestV31FindCJKNext(t *testing.T) {
	text := "甲 乙 甲 乙 甲"
	ms := findMatches(text, "甲")
	if len(ms) != 3 { t.Fatalf("expected 3 matches got %d", len(ms)) }
	for i := 1; i < len(ms); i++ { if ms[i][0] <= ms[i-1][0] { t.Fatalf("matches not ordered") } }
}

// D3163: 向上环绕(prev 从首个回绕到末个)。
func TestV31FindPrevWrap(t *testing.T) {
	d, p, done := v31FindPane(t, "x x x"); defer done()
	v31FindSet(d, p, "x x x", "x")
	d.find.current = 0
	if !d.sqlFindPrev() { t.Fatalf("prev failed") }
	if d.find.current != 2 { t.Fatalf("prev wrap expected 2 got %d", d.find.current) }
}

// D3164: 无命中时保留原选区(finishSQLFind 恢复 originalSel 条件)。
func TestV31FindNoHitKeepsSel(t *testing.T) {
	d, p, done := v31FindPane(t, "alpha beta"); defer done()
	p.SetSelection(2, 6)
	d.find.originalSel = [2]int{2, 6}
	// 查询无命中
	d.find.open = true; d.find.query = "zzz"; d.find.document = "alpha beta"; d.find.originalText = "alpha beta"
	d.find.matches = findMatches("alpha beta", "zzz"); d.find.hasSelection = false; d.find.pane = p
	d.finishSQLFind()
	a, c := p.SelectionEndpoints()
	if a != 2 || c != 6 { t.Fatalf("no-hit did not keep selection: %d,%d", a, c) }
}

// D3165: 关闭查找恢复反向选区(anchor>caret 方向保持)。
func TestV31FindCloseRestoresReverse(t *testing.T) {
	d, p, done := v31FindPane(t, "one two three"); defer done()
	p.SetSelection(7, 3) // 反向
	a0, c0 := p.SelectionEndpoints()
	d.find.originalSel = [2]int{a0, c0}
	v31FindSet(d, p, "one two three", "two")
	d.finishSQLFind()
	a, c := p.SelectionEndpoints()
	if a != a0 || c != c0 { t.Fatalf("close did not restore reverse: %d,%d want %d,%d", a, c, a0, c0) }
}
