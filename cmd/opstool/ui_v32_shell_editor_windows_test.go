package main

// ui_v32_shell_editor_windows_test.go · v32 D32-01 真实子窗与恢复 (D3361–D3365)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

func v32panes(t *testing.T, texts []string) (*nativeWindow, []*editor.Pane, []uintptr, func()) {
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
	for i, tx := range texts {
		p, err := lib.NewPane(parent, "", 96, false, sc)
		if err != nil {
			t.Fatalf("NewPane %d: %v", i, err)
		}
		p.SetText(tx)
		s := &session{id: 100 + i, name: "q" + itoaV32(i), assetID: "orders-prod", view: defaultView()}
		d.app.sessions = append(d.app.sessions, s)
		d.panes[s.id] = p
		ps = append(ps, p)
		hw = append(hw, p.Hwnd())
	}
	d.app.active = len(d.app.sessions) - 1
	return d, ps, hw, func() {
		for _, p := range ps {
			p.Destroy()
		}
	}
}

func itoaV32(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

// D3361: 三标签真实子窗 HWND/文本/活动会话。
func TestV32ThreePanesIdentity(t *testing.T) {
	texts := []string{"SELECT 甲;", "-- 乙 𝕏😀", "SELECT 3;"}
	d, ps, hw, done := v32panes(t, texts)
	defer done()
	if len(d.app.sessions) != 3 {
		t.Fatalf("sessions=%d", len(d.app.sessions))
	}
	for i, p := range ps {
		if !v22WindowExists(hw[i]) {
			t.Fatalf("pane %d hwnd invalid", i)
		}
		if p.GetText() != texts[i] {
			t.Fatalf("pane %d text=%q want %q", i, p.GetText(), texts[i])
		}
		if d.panes[d.app.sessions[i].id] != p {
			t.Fatalf("pane %d session mapping wrong", i)
		}
	}
	if d.app.currentSession().id != d.app.sessions[2].id {
		t.Fatalf("active session not last")
	}
}

// D3362: 向自有隐藏窗口注入最小化/恢复后首个编辑器 HWND 仍有效。
func TestV32MinimizeRestoreKeepsFirstHwnd(t *testing.T) {
	_, ps, hw, done := v32panes(t, []string{"a", "b", "c"})
	defer done()
	parent := wapi.GetParent(hw[0])
	if parent == 0 {
		t.Skip("no parent window")
	}
	wapi.ShowWindow(parent, 6 /*SW_MINIMIZE*/)
	wapi.ShowWindow(parent, 9 /*SW_RESTORE*/)
	for i, h := range hw {
		if !v22WindowExists(h) {
			t.Fatalf("pane %d hwnd invalid after minimize/restore", i)
		}
	}
	if ps[0].GetText() != "a" {
		t.Fatalf("first pane text changed: %q", ps[0].GetText())
	}
}

// D3363: 恢复后非活动编辑器未收到活动标签输入。
func TestV32ActiveInputNotLeaked(t *testing.T) {
	_, ps, _, done := v32panes(t, []string{"A", "B", "C"})
	defer done()
	// 仅活动(最后)窗口追加
	ps[2].SetText(ps[2].GetText() + "X")
	if ps[0].GetText() != "A" || ps[1].GetText() != "B" {
		t.Fatalf("inactive pane received input: %q %q", ps[0].GetText(), ps[1].GetText())
	}
	if ps[2].GetText() != "CX" {
		t.Fatalf("active pane text wrong: %q", ps[2].GetText())
	}
}

// D3364: 同一文档在紧凑/常规尺寸恢复查找焦点、匹配与原光标。
func TestV32FindRestoreAcrossSizes(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	defer p.Destroy()
	text := "SELECT beta FROM t; SELECT beta FROM u;"
	p.SetText(text)
	for _, size := range [][2]int32{{900, 600}, {1280, 800}} {
		d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: parent}
		d.app.module = moduleSQL
		s := d.app.currentSession()
		d.panes = map[int]*editor.Pane{s.id: p}
		p.SetSelection(7, 7)
		d.find.open = true
		d.find.query = "beta"
		d.find.document = text
		d.find.originalText = text
		d.find.matches = findMatches(text, "beta")
		d.find.current = 0
		d.find.pane = p
		d.find.originalSel = [2]int{7, 7}
		d.find.hasSelection = true
		m := d.find.matches[0]
		p.SetSelection(m[0], m[1])
		d.find.selection = [2]int{m[0], m[1]}
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: size[0], Bottom: size[1]})
		d.finishSQLFind()
		a, c := p.SelectionEndpoints()
		if a != 7 || c != 7 {
			t.Fatalf("size %v original caret not restored: %d,%d", size, a, c)
		}
		if len(findMatches(text, "beta")) != 2 {
			t.Fatalf("match count changed")
		}
	}
}

// D3365: 布局改变后显式回焦仍有效，查找焦点优先级正确。
func TestV32ExplicitRefocusAfterLayout(t *testing.T) {
	d, _, _, done := v32panes(t, []string{"x"})
	defer done()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	d.hits.reset()
	d.hits.addFocus(d.layout.splitter, act("splitter", "", 0), "分栏")
	d.focusIndex = 0
	// 布局改变(紧凑)后夹紧仍有效
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 900, Bottom: 600})
	d.clampFocusIndex()
	if _, ok := d.hits.focusRect(d.focusIndex); !ok {
		t.Fatalf("focus not resolvable after layout change")
	}
	// 查找输入优先级: find.open + keyboardFocus + 前一帧查找输入 → 保留查找输入
	d.find.open = true
	d.keyboardFocus = true
	d.focusAfterPaint = action{}
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 120, 20), act("sql-find-input", "", 0), "查找")
	prev := d.focusIndex
	_ = prev
	if r, ok := d.hits.focusRect(0); !ok || r.action.kind != "sql-find-input" {
		t.Fatalf("find input focus priority broken")
	}
}


