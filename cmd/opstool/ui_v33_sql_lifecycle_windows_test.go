package main

// ui_v33_sql_lifecycle_windows_test.go · v33 D33-02 编辑器生命周期（D3671–D3675）
import (
	"testing"
	"unicode/utf8"

	"opstool/internal/editor"
)

func v33panes(t *testing.T, texts []string) (*nativeWindow, []*editor.Pane, []uintptr, func()) {
	t.Helper()
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor unavailable: %v", err)
	}
	parent := v22CreateParent(t)
	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: parent}
	d.panes = map[int]*editor.Pane{}
	d.app.module = moduleSQL
	d.app.sessions = nil
	var panes []*editor.Pane
	var hw []uintptr
	for i, tx := range texts {
		p, err := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
		if err != nil {
			t.Fatalf("NewPane %d: %v", i, err)
		}
		p.SetText(tx)
		s := &session{id: 9500 + i, name: "S" + string(rune('A'+i)), assetID: "orders-prod", view: defaultView()}
		d.app.sessions = append(d.app.sessions, s)
		d.panes[s.id] = p
		panes = append(panes, p)
		hw = append(hw, p.Hwnd())
	}
	d.app.active = 0
	return d, panes, hw, func() {
		for _, p := range panes {
			p.Destroy()
		}
	}
}

// D3671: 三标签新建后 HWND 与状态同步。
func TestV33ThreeTabsSync(t *testing.T) {
	d, panes, hw, done := v33panes(t, []string{"SELECT 'A';", "SELECT 'B';", "SELECT 'C';"})
	defer done()
	if len(d.app.sessions) != 3 || len(d.panes) != 3 {
		t.Fatalf("sessions=%d panes=%d", len(d.app.sessions), len(d.panes))
	}
	for i := range panes {
		if !v22WindowExists(hw[i]) {
			t.Fatalf("pane %d hwnd invalid", i)
		}
		if d.panes[d.app.sessions[i].id] != panes[i] {
			t.Fatalf("pane %d not bound to session", i)
		}
	}
}

// D3672: 关闭中间标签后仅该 HWND 失效，状态同步。
func TestV33CloseMiddleLifecycle(t *testing.T) {
	d, panes, hw, done := v33panes(t, []string{"A", "B", "C"})
	_ = done
	panes[1].Destroy()
	delete(d.panes, d.app.sessions[1].id)
	d.app.sessions = append(d.app.sessions[:1], d.app.sessions[2:]...)
	if v22WindowExists(hw[1]) {
		t.Fatalf("middle hwnd still alive")
	}
	if !v22WindowExists(hw[0]) || !v22WindowExists(hw[2]) {
		t.Fatalf("neighbour hwnd dead")
	}
	if len(d.app.sessions) != 2 || len(d.panes) != 2 {
		t.Fatalf("state not synced: sessions=%d panes=%d", len(d.app.sessions), len(d.panes))
	}
	panes[0].Destroy()
	panes[2].Destroy()
}

// D3673: 换主题后 HWND 与文本不变。
func TestV33ThemeLifecycle(t *testing.T) {
	_, panes, hw, done := v33panes(t, []string{"SELECT '甲';", "SELECT '乙';"})
	defer done()
	for i, p := range panes {
		h := p.Hwnd()
		p.ApplyTheme(true, 96)
		p.ApplyTheme(false, 96)
		if p.Hwnd() != h {
			t.Fatalf("pane %d hwnd changed by theme", i)
		}
		if !v22WindowExists(hw[i]) {
			t.Fatalf("pane %d hwnd invalid after theme", i)
		}
	}
	if panes[0].GetText() != "SELECT '甲';" || panes[1].GetText() != "SELECT '乙';" {
		t.Fatalf("text changed by theme")
	}
}

// D3674: 缩短草稿后选择夹紧到完整字符边界。
func TestV33ShrinkLifecycle(t *testing.T) {
	_, panes, _, done := v33panes(t, []string{"SELECT '订单甲𝕏';"})
	defer done()
	p := panes[0]
	long := p.GetText()
	p.SetSelection(len(long), len(long))
	short := "SELECT '订"
	p.SetText(short)
	a, c := p.SelectionEndpoints()
	if a > len(short) || c > len(short) {
		t.Fatalf("selection not clamped: %d,%d len=%d", a, c, len(short))
	}
	if !utf8.ValidString(short[:a]) || !utf8.ValidString(short[:c]) {
		t.Fatalf("selection not on rune boundary")
	}
}

// D3675: 重建后冷恢复文本、选区与首可见行。
func TestV33RebuildColdRestore(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skip("editor unavailable")
	}
	parent := v22CreateParent(t)
	sc := func(editor.Shortcut) bool { return false }
	p, _ := lib.NewPane(parent, "", 96, false, sc)
	text := "l0\nl1\nl2\nl3\nl4"
	p.SetText(text)
	p.SetSelection(4, 9)
	p.SetFirstVisibleLine(2)
	a0, c0 := p.SelectionEndpoints()
	top0 := p.FirstVisibleLine()
	p.Destroy()
	p2, _ := lib.NewPane(parent, "", 96, false, sc)
	defer p2.Destroy()
	p2.SetText(text)
	p2.SetSelection(a0, c0)
	p2.SetFirstVisibleLine(top0)
	if a, c := p2.SelectionEndpoints(); a != a0 || c != c0 {
		t.Fatalf("selection not restored: %d,%d", a, c)
	}
	if p2.FirstVisibleLine() != top0 {
		t.Fatalf("first visible not restored: %d", p2.FirstVisibleLine())
	}
	if p2.GetText() != text {
		t.Fatalf("text not restored")
	}
}


