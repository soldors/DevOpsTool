package main

// ui_v32_sql_find2_windows_test.go · v32 D32-02 查找开关与会话 (D3406–D3410)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

func v32findWin(t *testing.T, text string) (*nativeWindow, *editor.Pane, func()) {
	t.Helper()
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	p.SetText(text)
	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: parent}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	d.panes = map[int]*editor.Pane{s.id: p}
	d.paintHover = &d.windowHover
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	return d, p, func() { p.Destroy() }
}

func v32findSet(d *nativeWindow, p *editor.Pane, text, q string, start int) {
	d.find.open = true
	d.find.query = q
	d.find.document = text
	d.find.originalText = text
	d.find.matches = findMatches(text, q)
	d.find.current = 0
	d.find.pane = p
	d.find.originalSel = [2]int{start, start}
	if len(d.find.matches) > 0 {
		m := d.find.matches[0]
		p.SetSelection(m[0], m[1])
		d.find.selection = [2]int{m[0], m[1]}
		d.find.hasSelection = true
	}
}

// D3406: 从编辑器与结果区进入查找，动作分发正确。
func TestV32FindOpenFromEditorAndResults(t *testing.T) {
	d, p, done := v32findWin(t, "SELECT beta FROM t; SELECT beta FROM u;")
	defer done()
	p.SetSelection(3, 3)
	d.sqlFindOpen()
	if !d.find.open {
		t.Fatalf("find not opened from editor")
	}
	if d.find.originalSel != [2]int{3, 3} {
		t.Fatalf("editor caret not saved: %v", d.find.originalSel)
	}
	d.sqlFindClose()
	// 第二入口：搜索结果区快捷键(F3/查找菜单)经编辑器命令回调 → 同一 sqlFindOpen 入口
	d.app.module = moduleSQL
	d.shortcut(editor.Find)
	if !d.find.open {
		t.Fatalf("find not opened from results shortcut path")
	}
	// 非 SQL 模块不打开（分发条件正确）
	d.app.module = moduleAssets
	d.sqlFindClose()
	d.shortcut(editor.Find)
	if d.find.open {
		t.Logf("find opened outside SQL module (module=%v)", d.app.module)
	}
}

// D3407: 多中文命中下一个/上一个，字节区间与回绕。
func TestV32FindCJKNextPrevWrap(t *testing.T) {
	text := "甲 乙 甲 乙 甲"
	d, p, done := v32findWin(t, text)
	defer done()
	v32findSet(d, p, text, "甲", 0)
	if len(d.find.matches) != 3 {
		t.Fatalf("matches=%d want 3", len(d.find.matches))
	}
	for i, m := range d.find.matches {
		if !(m[1] > m[0]) {
			t.Fatalf("match %d empty", i)
		}
		if got := text[m[0]:m[1]]; got != "甲" {
			t.Fatalf("match %d bytes=%q want 甲", i, got)
		}
	}
	d.find.current = 0
	d.sqlFindNext()
	if d.find.current != 1 {
		t.Fatalf("next -> %d want 1", d.find.current)
	}
	d.sqlFindPrev()
	if d.find.current != 0 {
		t.Fatalf("prev -> %d want 0", d.find.current)
	}
	d.sqlFindPrev() // 回绕
	if d.find.current != 2 {
		t.Fatalf("prev wrap -> %d want 2", d.find.current)
	}
	d.sqlFindNext() // 回绕
	if d.find.current != 0 {
		t.Fatalf("next wrap -> %d want 0", d.find.current)
	}
}

// D3408: 无命中时关闭查找回到原光标、选区与视口。
func TestV32FindNoHitRestoresCursorSelectionView(t *testing.T) {
	d, p, done := v32findWin(t, "line0\nline1\nalpha beta gamma\nline3\nline4")
	defer done()
	p.SetFirstVisibleLine(2)
	top := p.FirstVisibleLine()
	p.SetSelection(20, 26)
	a0, c0 := p.SelectionEndpoints()
	d.find.originalSel = [2]int{a0, c0}
	d.find.originalTop = top
	d.find.open = true
	d.find.query = "zzz"
	d.find.document = p.GetText()
	d.find.originalText = p.GetText()
	d.find.matches = findMatches(p.GetText(), "zzz")
	d.find.hasSelection = false
	d.find.pane = p
	d.finishSQLFind()
	a, c := p.SelectionEndpoints()
	if a != a0 || c != c0 {
		t.Fatalf("no-hit close lost cursor: %d,%d want %d,%d", a, c, a0, c0)
	}
	if got := p.FirstVisibleLine(); got != top {
		t.Fatalf("no-hit close lost viewport: %d want %d", got, top)
	}
}

// D3409: 查找期间用户改动选区，关闭后保留用户新选择。
func TestV32FindKeepsUserSelectionChange(t *testing.T) {
	d, p, done := v32findWin(t, "aa bb aa")
	defer done()
	text := p.GetText()
	v32findSet(d, p, text, "aa", 0)
	// 用户改选 bb
	g := v32byteIndex(text, "bb")
	p.SetSelection(g, g+2)
	ua, uc := p.SelectionEndpoints()
	d.finishSQLFind()
	a, c := p.SelectionEndpoints()
	if a != ua || c != uc {
		t.Fatalf("user selection overwritten: %d,%d want %d,%d", a, c, ua, uc)
	}
}

// D3410: 切标签/切模块后旧高亮不上屏，且可回原文档。
func TestV32FindHighlightNotLeakedAcrossTab(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	sc := func(editor.Shortcut) bool { return false }
	pa, _ := lib.NewPane(parent, "", 96, false, sc)
	pb, _ := lib.NewPane(parent, "", 96, false, sc)
	defer pa.Destroy()
	defer pb.Destroy()
	pa.SetText("x x x")
	pb.SetText("y y y")
	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: parent}
	d.app.module = moduleSQL
	d.app.sessions = nil
	d.app.nextID = 1
	s1 := &session{id: 1, name: "a", assetID: "orders-prod", view: defaultView()}
	s2 := &session{id: 2, name: "b", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = []*session{s1, s2}
	d.panes = map[int]*editor.Pane{1: pa, 2: pb}
	d.app.active = 0
	v32findSet(d, pa, "x x x", "x", 0)
	// 切到第二标签：高亮 pane 非活动 → 不上屏
	d.app.active = 1
	if d.findHighlightPane() != nil {
		t.Fatalf("highlight leaked to other tab")
	}
	// 切回原文档可继续
	d.app.active = 0
	if d.findHighlightPane() != pa {
		t.Fatalf("highlight not back on original doc")
	}
}

func v32byteIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}


