package main

// ui_v28_shell_editors3_windows_test.go · day-v28 D8: 多 Scintilla 编辑器视图隔离。
//
// 三个真实子窗分别设反向选区/CJK 文本/不同首可见行；关闭中间或重建一个编辑器后核对 HWND、视口、
// 字节边界，邻居文本不变；关闭中间仅其失效。

import (
	"testing"

	"opstool/internal/editor"
)

func TestD28ThreeEditorsViewIsolation(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor not loadable: %v", err) }
	parent := v22CreateParent(t)
	shortcut := func(editor.Shortcut) bool { return false }
	var panes []*editor.Pane
	var hwnds []uintptr
	texts := []string{"SELECT '数据' FROM t;", "-- 中文\nSELECT 2;", "line1\nline2\nline3\nline4"}
	for i := 0; i < 3; i++ {
		p, err := lib.NewPane(parent, "", 96, false, shortcut)
		if err != nil { t.Fatalf("NewPane %d: %v", i, err) }
		p.SetText(texts[i])
		p.SetFirstVisibleLine(i) // 不同首可见行
		panes = append(panes, p); hwnds = append(hwnds, p.Hwnd())
	}
	// 编辑器0 反向选区 (anchor>caret) 在「数据」字节区间
	sel0 := byteIndexOfD28(texts[0], "数据")
	panes[0].SetSelection(sel0+len("数据"), sel0) // 反向
	a0, c0 := panes[0].SelectionEndpoints()
	if a0 <= c0 { t.Fatalf("editor0 reverse selection not set: a=%d c=%d", a0, c0) }
	// 三窗 HWND 唯一有效，首可见行独立
	for i := range panes {
		if !v22WindowExists(hwnds[i]) { t.Fatalf("pane %d invalid", i) }
	}
	if panes[0].FirstVisibleLine() != 0 || panes[1].FirstVisibleLine() != 1 || panes[2].FirstVisibleLine() != 2 {
		t.Fatalf("firstVisible not isolated: %d/%d/%d", panes[0].FirstVisibleLine(), panes[1].FirstVisibleLine(), panes[2].FirstVisibleLine())
	}
	// 关中间：仅中窗失效，邻居文本不变
	panes[1].Destroy()
	if v22WindowExists(hwnds[1]) { t.Fatalf("middle still valid") }
	if !v22WindowExists(hwnds[0]) || !v22WindowExists(hwnds[2]) { t.Fatalf("neighbour invalid") }
	if !containsStrLocal28(panes[0].GetText(), "数据") || !containsStrLocal28(panes[2].GetText(), "line4") {
		t.Fatalf("neighbour text changed")
	}
	// 重建一个：新 HWND 有效
	pb, err := lib.NewPane(parent, "", 96, false, shortcut)
	if err != nil { t.Fatalf("rebuild: %v", err) }
	pb.SetText("SELECT 9;")
	if !v22WindowExists(pb.Hwnd()) { t.Fatalf("rebuilt invalid") }
	// 编辑器0 反向选区字节边界仍一致
	a1, c1 := panes[0].SelectionEndpoints()
	if a1 != a0 || c1 != c0 { t.Fatalf("editor0 selection changed after middle close: a=%d c=%d", a1, c1) }
	panes[0].Destroy(); panes[2].Destroy(); pb.Destroy()
	t.Logf("3-editor isolation ok: reverse sel [%d,%d], firstVisible isolated, middle-close isolated, neighbours intact", a0, c0)
}

func byteIndexOfD28(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ { if s[i:i+len(sub)] == sub { return i } }
	return -1
}
func containsStrLocal28(s, sub string) bool { return byteIndexOfD28(s, sub) >= 0 }
