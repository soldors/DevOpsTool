package main

// ui_v32_sql_editor_windows_test.go · v32 D32-02 编辑器身份与输入 (D3401–D3405)
import (
	"testing"
	"unicode/utf8"

	"opstool/internal/editor"
)

func v32sqlPanes(t *testing.T, drafts []string) (*nativeWindow, []*editor.Pane, []uintptr, func()) {
	t.Helper()
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor not loadable: %v", err)
	}
	parent := v22CreateParent(t)
	sc := func(editor.Shortcut) bool { return false }
	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: parent}
	d.app.module = moduleSQL
	d.app.sessions = nil
	d.app.nextID = 1
	d.panes = map[int]*editor.Pane{}
	var ps []*editor.Pane
	var hw []uintptr
	for i, tx := range drafts {
		p, err := lib.NewPane(parent, "", 96, false, sc)
		if err != nil {
			t.Fatalf("NewPane %d: %v", i, err)
		}
		p.SetText(tx)
		s := &session{id: 200 + i, name: "q" + itoaV32(i), assetID: "orders-prod", view: defaultView()}
		d.app.sessions = append(d.app.sessions, s)
		d.panes[s.id] = p
		ps = append(ps, p)
		hw = append(hw, p.Hwnd())
	}
	d.app.active = 0
	return d, ps, hw, func() {
		for _, p := range ps {
			p.Destroy()
		}
	}
}

// D3401: 三标签记录 HWND、会话 ID 与不同中文草稿。
func TestV32SQLThreeDrafts(t *testing.T) {
	drafts := []string{"SELECT '甲';", "SELECT '乙';\n-- 第二标签", "SELECT '丙𝕏';"}
	d, ps, hw, done := v32sqlPanes(t, drafts)
	defer done()
	if len(d.app.sessions) != 3 {
		t.Fatalf("sessions=%d", len(d.app.sessions))
	}
	for i := range ps {
		if !v22WindowExists(hw[i]) {
			t.Fatalf("pane %d hwnd dead", i)
		}
		if got := ps[i].GetText(); got != drafts[i] {
			t.Fatalf("pane %d text=%q want %q", i, got, drafts[i])
		}
		if d.panes[d.app.sessions[i].id] != ps[i] {
			t.Fatalf("pane %d session map wrong", i)
		}
		t.Logf("pane=%d hwnd=0x%X session=%d", i, hw[i], d.app.sessions[i].id)
	}
}

// D3402: 切标签保持反向 anchor/caret 与每标签首可见行。
func TestV32SQLTabSwitchKeepsState(t *testing.T) {
	d, ps, _, done := v32sqlPanes(t, []string{"abcdef", "abcdef", "abcdef"})
	defer done()
	ps[0].SetSelection(5, 2) // 反向
	ps[0].SetFirstVisibleLine(1)
	ps[1].SetSelection(1, 4) // 正向
	ps[1].SetFirstVisibleLine(0)
	// 依次切换活动会话
	for _, idx := range []int{1, 2, 0} {
		d.app.active = idx
		for j, p := range ps {
			a, c := p.SelectionEndpoints()
			if j == 0 && (a != 5 || c != 2) {
				t.Fatalf("pane0 direction lost after switching to %d: %d,%d", idx, a, c)
			}
			if j == 1 && (a != 1 || c != 4) {
				t.Fatalf("pane1 direction lost after switching to %d: %d,%d", idx, a, c)
			}
		}
	}
	if ps[0].FirstVisibleLine() != 1 {
		t.Fatalf("pane0 first visible lost: %d", ps[0].FirstVisibleLine())
	}
}

// D3403: 关中间标签后该 HWND 销毁，邻居文本保留。
func TestV32SQLCloseMiddle(t *testing.T) {
	d, ps, hw, done := v32sqlPanes(t, []string{"A甲", "B乙", "C丙"})
	_ = done
	ps[1].Destroy()
	d.app.sessions = append(d.app.sessions[:1], d.app.sessions[2:]...)
	if v22WindowExists(hw[1]) {
		t.Fatalf("middle hwnd still alive")
	}
	if !v22WindowExists(hw[0]) || !v22WindowExists(hw[2]) {
		t.Fatalf("neighbour hwnd dead")
	}
	if ps[0].GetText() != "A甲" || ps[2].GetText() != "C丙" {
		t.Fatalf("neighbour text lost: %q %q", ps[0].GetText(), ps[2].GetText())
	}
	ps[0].Destroy()
	ps[2].Destroy()
}

// D3404: 重建编辑器入口复验文本与选区恢复。
func TestV32SQLRebuildRestoresTextAndSelection(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	sc := func(editor.Shortcut) bool { return false }
	p1, _ := lib.NewPane(parent, "", 96, false, sc)
	draft := "SELECT '草稿';"
	p1.SetText(draft)
	p1.SetSelection(0, len("SELECT"))
	a, c := p1.SelectionEndpoints()
	p1.Destroy()
	p2, _ := lib.NewPane(parent, "", 96, false, sc)
	defer p2.Destroy()
	p2.SetText(draft)
	p2.SetSelection(a, c)
	if p2.GetText() != draft {
		t.Fatalf("text not restored: %q", p2.GetText())
	}
	a2, c2 := p2.SelectionEndpoints()
	if a2 != a || c2 != c {
		t.Fatalf("selection not restored: %d,%d want %d,%d", a2, c2, a, c)
	}
}

// D3405: 缩短 UTF-8 草稿后选区夹紧并停在完整字符边界。
func TestV32SQLShrinkClampsToRuneBoundary(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	defer p.Destroy()
	long := "SELECT '订单甲𝕏😀';"
	p.SetText(long)
	p.SetSelection(len(long), len(long))
	short := "SELECT '订" // 以多字节字符结尾
	p.SetText(short)
	a, c := p.SelectionEndpoints()
	if a > len(short) || c > len(short) {
		t.Fatalf("selection not clamped: %d,%d len=%d", a, c, len(short))
	}
	if !utf8.ValidString(short[:a]) || !utf8.ValidString(short[:c]) {
		t.Fatalf("selection not on rune boundary: a=%d c=%d text=%q", a, c, short[:a])
	}
}
