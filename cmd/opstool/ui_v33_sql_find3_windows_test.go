package main

// ui_v33_sql_find3_windows_test.go · v33 D33-02 查找与语句（D3666–D3670）
import (
	"strings"
	"testing"

	"opstool/internal/core/sqltext"
	"opstool/internal/editor"
)

func v33findWin(t *testing.T, text string) (*nativeWindow, *session, *editor.Pane) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	d.panes = map[int]*editor.Pane{}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.text = text
	lib, err := editor.Load()
	if err != nil {
		return d, s, nil
	}
	parent := v22CreateParent(t)
	pane, err := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	if err != nil {
		return d, s, nil
	}
	pane.SetText(text)
	d.panes[s.id] = pane
	return d, s, pane
}

// D3666: 中文循环查找与实际编辑选择一致。
func TestV33CJKLoopFind(t *testing.T) {
	d, s, pane := v33findWin(t, "甲 乙 甲 乙 甲")
	if pane == nil {
		t.Skip("editor unavailable")
	}
	defer pane.Destroy()
	d.find.open = true
	d.find.query = "甲"
	d.find.document = s.text
	d.find.originalText = s.text
	d.find.pane = pane
	d.find.matches = findMatches(s.text, "甲")
	d.find.current = 0
	if len(d.find.matches) != 3 {
		t.Fatalf("matches=%d want 3", len(d.find.matches))
	}
	// 依次下一个：每次都把选择落在当前匹配的字节区间
	for i := 0; i < 3; i++ {
		m := d.find.matches[d.find.current]
		pane.SetSelection(m[0], m[1])
		a, c := pane.SelectionEndpoints()
		if a != m[0] || c != m[1] {
			t.Fatalf("match %d selection=%d,%d want %d,%d", i, a, c, m[0], m[1])
		}
		d.sqlFindNext()
	}
	if d.find.current != 0 {
		t.Fatalf("loop did not return to 0: %d", d.find.current)
	}
}

// D3667: 非空反向选区执行时按归一化区间取语句。
func TestV33ReverseSelectionStatement(t *testing.T) {
	text := "SELECT a FROM x;\nSELECT b FROM y;"
	d, s, pane := v33findWin(t, text)
	_ = d
	if pane == nil {
		t.Skip("editor unavailable")
	}
	defer pane.Destroy()
	start := strings.Index(text, "SELECT b")
	end := start + len("SELECT b")
	pane.SetSelection(end, start)
	a, c := pane.SelectionEndpoints()
	if a < c {
		a, c = c, a
	}
	st, ok := sqltext.Locate(s.text, c, a)
	if !ok || !strings.Contains(st.Text, "SELECT b") {
		t.Fatalf("reverse selection statement=%q", st.Text)
	}
}

// D3668: 光标所在语句（多语句文档中间位置）。
func TestV33CursorStatement(t *testing.T) {
	text := "SELECT 1;\nSELECT 2;\nSELECT 3;"
	d, s, pane := v33findWin(t, text)
	_ = d
	if pane == nil {
		t.Skip("editor unavailable")
	}
	defer pane.Destroy()
	pos := strings.Index(text, "SELECT 2") + 3
	pane.SetSelection(pos, pos)
	a, c := pane.SelectionEndpoints()
	st, ok := sqltext.Locate(s.text, a, c)
	if !ok || !strings.Contains(st.Text, "SELECT 2") {
		t.Fatalf("cursor statement=%q", st.Text)
	}
}

// D3669: 查询无命中时查找不改变编辑选择。
func TestV33NoHitKeepsSelection(t *testing.T) {
	d, s, pane := v33findWin(t, "alpha beta gamma")
	if pane == nil {
		t.Skip("editor unavailable")
	}
	defer pane.Destroy()
	pane.SetSelection(6, 10)
	a0, c0 := pane.SelectionEndpoints()
	d.find.open = true
	d.find.query = "zzz"
	d.find.document = s.text
	d.find.originalText = s.text
	d.find.pane = pane
	d.find.matches = findMatches(s.text, "zzz")
	d.find.originalSel = [2]int{a0, c0}
	d.find.hasSelection = false
	d.finishSQLFind()
	a, c := pane.SelectionEndpoints()
	if a != a0 || c != c0 {
		t.Fatalf("no-hit changed selection: %d,%d want %d,%d", a, c, a0, c0)
	}
}

// D3670: 查找高亮存在时执行语句，高亮不被消费且语句取光标所在。
func TestV33RunWithHighlightKeepsIt(t *testing.T) {
	text := "SELECT alpha FROM t;\nSELECT beta FROM u;"
	d, s, pane := v33findWin(t, text)
	if pane == nil {
		t.Skip("editor unavailable")
	}
	defer pane.Destroy()
	d.mock = newMockService()
	pos := strings.Index(text, "SELECT beta")
	pane.SetSelection(pos, pos)
	d.find.open = true
	d.find.query = "alpha"
	d.find.document = text
	d.find.originalText = text
	d.find.pane = pane
	d.find.matches = findMatches(text, "alpha")
	d.find.current = 0
	m := d.find.matches[0]
	d.find.selection = [2]int{m[0], m[1]}
	d.find.hasSelection = true
	d.runCurrent()
	if d.app.runningSession != s.id {
		t.Fatalf("run not started")
	}
	v33waitRun(t, d, s)
	if len(d.find.matches) != 1 {
		t.Fatalf("highlight matches consumed: %v", d.find.matches)
	}
	if !d.find.open {
		t.Fatalf("find closed by run")
	}
}
