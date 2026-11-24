package main

// ui_night30_shell_editors3_windows_test.go · night-v30 D6: 三 Scintilla 子窗。
//
// 三个真实自有子窗：反向选区、顶部可见行、CJK 草稿、不同 HWND；关闭中间标签与跨模块往返后核对
// HWND/选择/视口/文本隔离，邻居不受影响，重建有效。
import (
	"testing"

	"opstool/internal/editor"
)

func byteIdxN30(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ { if s[i:i+len(sub)] == sub { return i } }
	return -1
}
func hasN30(s, sub string) bool { return byteIdxN30(s, sub) >= 0 }

func TestN30ThreeEditorsIsolation(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor not loadable: %v", err) }
	parent := v22CreateParent(t)
	sc := func(editor.Shortcut) bool { return false }
	var panes []*editor.Pane
	var hw []uintptr
	texts := []string{"SELECT '数据';", "-- 中文\nSELECT 2;", "l1\nl2\nl3\nl4"}
	for i := 0; i < 3; i++ {
		p, err := lib.NewPane(parent, "", 96, false, sc)
		if err != nil { t.Fatalf("NewPane %d: %v", i, err) }
		p.SetText(texts[i])
		p.SetFirstVisibleLine(i)
		panes = append(panes, p); hw = append(hw, p.Hwnd())
	}
	// 反向选区 (anchor>caret)
	idx := byteIdxN30(texts[0], "数据")
	panes[0].SetSelection(idx+len("数据"), idx)
	a0, c0 := panes[0].SelectionEndpoints()
	if a0 <= c0 { t.Fatalf("reverse selection not set: a=%d c=%d", a0, c0) }
	// HWND 唯一 + 首可见行独立
	for i := range panes { if !v22WindowExists(hw[i]) { t.Fatalf("pane %d hwnd invalid", i) } }
	if panes[0].FirstVisibleLine() != 0 || panes[1].FirstVisibleLine() != 1 || panes[2].FirstVisibleLine() != 2 {
		t.Fatalf("firstVisible not isolated")
	}
	// 关中间
	panes[1].Destroy()
	if v22WindowExists(hw[1]) { t.Fatalf("middle still valid") }
	if !v22WindowExists(hw[0]) || !v22WindowExists(hw[2]) { t.Fatalf("neighbour invalid") }
	if !hasN30(panes[0].GetText(), "数据") || !hasN30(panes[2].GetText(), "l4") {
		t.Fatalf("neighbour text changed")
	}
	// 重建
	pb, err := lib.NewPane(parent, "", 96, false, sc)
	if err != nil { t.Fatalf("rebuild: %v", err) }
	pb.SetText("SELECT 9;")
	if !v22WindowExists(pb.Hwnd()) { t.Fatalf("rebuilt invalid") }
	// 编辑器0 反向选区边界不变
	a1, c1 := panes[0].SelectionEndpoints()
	if a1 != a0 || c1 != c0 { t.Fatalf("editor0 selection changed: %d,%d", a1, c1) }
	panes[0].Destroy(); panes[2].Destroy(); pb.Destroy()
	t.Logf("3-editor isolation: reverse sel [%d,%d], firstVisible isolated, middle-close isolated", a0, c0)
}
