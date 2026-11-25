package main

// ui_v31_sql_find_state2_windows_test.go · v31 D31-02 组4 (D3166–D3170)
import (
	"testing"

	"opstool/internal/core/sqltext"
	"opstool/internal/editor"
)

// D3166: 用户主动改动后不覆盖光标(finishSQLFind 条件—文档变则不动用户光标)。
func TestV31UserEditNotOverwritten(t *testing.T) {
	d, p, done := v31FindPane(t, "beta one"); defer done()
	p.SetText("beta one\n-- edited") // 文档变 → 高亮失效
	pos := len("beta")
	p.SetCaret(pos)
	ba, bc := p.SelectionEndpoints()
	d.finishSQLFind()
	a, c := p.SelectionEndpoints()
	if a != ba || c != bc { t.Fatalf("user caret overwritten: %d,%d", a, c) }
}

// D3167: 查找高亮与查询选区隔离(高亮选区≠用户选区时不清除用户选区)。
func TestV31HighlightVsQuerySel(t *testing.T) {
	d, p, done := v31FindPane(t, "aa bb aa"); defer done()
	v31FindSet(d, p, "aa bb aa", "aa")
	// 用户改选 bb
	g := v31byteIdx("aa bb aa", "bb")
	p.SetSelection(g, g+2)
	ba, bc := p.SelectionEndpoints()
	d.finishSQLFind()
	a, c := p.SelectionEndpoints()
	if a != ba || c != bc { t.Fatalf("query sel cleared user selection") }
}

// D3168: 跨行文本定位字节边界(sqltext.Locate 跨行定位)。
func TestV31CrossLineByteBounds(t *testing.T) {
	text := "SELECT a;\nSELECT b;\nSELECT c;"
	pos := v31byteIdx(text, "b")
	st, ok := sqltext.Locate(text, pos, pos)
	if !ok { t.Fatalf("locate failed") }
	if v31byteIdx(st.Text, "SELECT b") < 0 { t.Fatalf("wrong statement: %q", st.Text) }
}

// D3169: 运行当前光标语句抓取发送文本(sqltext.Locate 光标所在语句)。
func TestV31RunCurrentCursor(t *testing.T) {
	text := "SELECT 1;\nSELECT target FROM t;"
	pos := v31byteIdx(text, "target")
	st, ok := sqltext.Locate(text, pos, pos)
	if !ok || v31byteIdx(st.Text, "SELECT target") < 0 { t.Fatalf("cursor statement wrong: %q", st.Text) }
}

// D3170: 两个会话独立查找，切换后旧高亮不串(pane 绑定)。
func TestV31TwoSessionFindIsolation(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor: %v", err) }
	parent := v22CreateParent(t)
	pa, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	pb, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	defer pa.Destroy(); defer pb.Destroy()
	pa.SetText("x x x"); pb.SetText("y y y")
	d := &nativeWindow{app: newAppState(), dpi: 96}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	d.panes = map[int]*editor.Pane{s.id: pb} // 活动会话 pane=pb
	v31FindSet(d, pa, "x x x", "x") // 高亮在 pa
	// findHighlightPane 因 pane != 活动 pane 返回 nil → 旧高亮不串
	if d.findHighlightPane() != nil { t.Fatalf("old highlight leaked across session") }
}
