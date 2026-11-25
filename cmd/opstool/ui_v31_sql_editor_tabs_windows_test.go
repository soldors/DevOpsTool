package main

// ui_v31_sql_editor_tabs_windows_test.go · v31 D31-02 编辑器选区视口标签 组1 (D3151–D3155)
import (
	"testing"

	"opstool/internal/editor"
)

func v31byteIdx(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ { if s[i:i+len(sub)] == sub { return i } }
	return -1
}
func v31has(s, sub string) bool { return v31byteIdx(s, sub) >= 0 }

func v31Panes(t *testing.T, texts []string) ([]*editor.Pane, []uintptr, func()) {
	t.Helper()
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor not loadable: %v", err) }
	parent := v22CreateParent(t)
	sc := func(editor.Shortcut) bool { return false }
	var panes []*editor.Pane
	var hw []uintptr
	for _, tx := range texts {
		p, err := lib.NewPane(parent, "", 96, false, sc)
		if err != nil { t.Fatalf("NewPane: %v", err) }
		p.SetText(tx)
		panes = append(panes, p); hw = append(hw, p.Hwnd())
	}
	return panes, hw, func() { for _, p := range panes { p.Destroy() } }
}

// D3151: 三标签分别输入中文与辅助平面字符，文本往返完整。
func TestV31ThreeTabsCJK(t *testing.T) {
	texts := []string{"订单甲𝕏😀", "第二标签中文", "third ASCII"}
	panes, hw, done := v31Panes(t, texts); defer done()
	for i, p := range panes {
		if !v22WindowExists(hw[i]) { t.Fatalf("pane %d hwnd invalid", i) }
		if p.GetText() != texts[i] { t.Fatalf("pane %d text mismatch: %q", i, p.GetText()) }
	}
}

// D3152: 记录各标签 anchor/caret 方向（反向选区方向保持，独立）。
func TestV31AnchorCaretDirection(t *testing.T) {
	panes, _, done := v31Panes(t, []string{"abcdef", "abcdef", "abcdef"}); defer done()
	// pane0 反向 [5,2]; pane1 正向 [1,4]
	panes[0].SetSelection(5, 2)
	panes[1].SetSelection(1, 4)
	a0, c0 := panes[0].SelectionEndpoints()
	a1, c1 := panes[1].SelectionEndpoints()
	if a0 != 5 || c0 != 2 { t.Fatalf("pane0 direction lost: a=%d c=%d", a0, c0) }
	if a1 != 1 || c1 != 4 { t.Fatalf("pane1 direction wrong: a=%d c=%d", a1, c1) }
}

// D3153: 滚动到不同页保存首可见行，独立。
func TestV31FirstVisiblePerTab(t *testing.T) {
	panes, _, done := v31Panes(t, []string{"l0\nl1\nl2\nl3\nl4", "a\nb\nc\nd\ne", "x\ny\nz"}); defer done()
	panes[0].SetFirstVisibleLine(2)
	panes[1].SetFirstVisibleLine(1)
	if panes[0].FirstVisibleLine() != 2 || panes[1].FirstVisibleLine() != 1 { t.Fatalf("firstVisible not isolated") }
}

// D3154: 关中间标签确认 HWND 生命周期（仅中窗失效，邻居活）。
func TestV31CloseMiddleHWND(t *testing.T) {
	panes, hw, done := v31Panes(t, []string{"a", "b", "c"})
	_ = done
	panes[1].Destroy()
	if v22WindowExists(hw[1]) { t.Fatalf("middle still alive") }
	if !v22WindowExists(hw[0]) || !v22WindowExists(hw[2]) { t.Fatalf("neighbour invalid") }
	panes[0].Destroy(); panes[2].Destroy()
}

// D3155: 切主题后核对各自文本不变。
func TestV31ThemeKeepsText(t *testing.T) {
	panes, _, done := v31Panes(t, []string{"甲𝕏", "乙", "丙"}); defer done()
	for _, p := range panes { p.ApplyTheme(true, 96) }
	if panes[0].GetText() != "甲𝕏" || panes[1].GetText() != "乙" || panes[2].GetText() != "丙" {
		t.Fatalf("text changed after theme")
	}
}
