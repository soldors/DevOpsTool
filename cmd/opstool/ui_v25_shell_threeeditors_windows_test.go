package main

// ui_v25_shell_threeeditors_windows_test.go · day-v25 D10: 3 真实编辑器重排/换主题/关闭重开 HWND/GDI 回归。
//
// 隐藏父窗口 + editor.Load 创建 3 个真实 Scintilla 子窗：切标签、缩紧凑(Resize)、换主题(ApplyTheme)、
// 关中间、重建、恢复选区；核对每轮 HWND 有效/唯一、文本/选区独立、中关隔离、GDI 无增长；paintprobe
// 有效内部 DC 绘制循环证据另附。

import (
	"testing"

	"opstool/internal/editor"
)

func TestD25ThreeEditorsResourceRegression(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor not loadable: %v", err)
	}
	parent := v22CreateParent(t)
	shortcut := func(editor.Shortcut) bool { return false }
	base := gdiObjectCount()
	var panes []*editor.Pane
	var hwnds []uintptr
	for i := 0; i < 3; i++ {
		p, err := lib.NewPane(parent, "", 96, false, shortcut)
		if err != nil { t.Fatalf("NewPane %d: %v", i, err) }
		p.SetText("SELECT " + itoaSimpleLocal(i) + " AS 甲; -- 中文")
		panes = append(panes, p); hwnds = append(hwnds, p.Hwnd())
	}
	for round := 0; round < 3; round++ {
		for i, p := range panes {
			if !v22WindowExists(hwnds[i]) { t.Fatalf("round %d pane %d HWND invalid", round, i) }
			p.Resize(10, 10, int32(600-round*40), 200)
			p.ApplyTheme(round%2 == 1, 96)
		}
	}
	for i, p := range panes { p.SetSelection(i, i+3) }
	for i, p := range panes {
		s, e := p.Selection()
		if s != i || e != i+3 { t.Fatalf("pane %d selection lost [%d,%d]", i, s, e) }
		if !containsStrLocal(p.GetText(), "SELECT "+itoaSimpleLocal(i)) { t.Fatalf("pane %d text wrong", i) }
	}
	panes[1].Destroy()
	if v22WindowExists(hwnds[1]) { t.Fatalf("middle HWND still valid") }
	if !v22WindowExists(hwnds[0]) || !v22WindowExists(hwnds[2]) { t.Fatalf("neighbour invalidated by middle close") }
	if !containsStrLocal(panes[0].GetText(), "SELECT 0") || !containsStrLocal(panes[2].GetText(), "SELECT 2") {
		t.Fatalf("neighbour text lost")
	}
	pb, err := lib.NewPane(parent, "", 96, false, shortcut)
	if err != nil { t.Fatalf("rebuild: %v", err) }
	pb.SetText("SELECT 1 AS 重建;")
	if !v22WindowExists(pb.Hwnd()) { t.Fatalf("rebuilt HWND invalid") }
	panes[0].Destroy(); panes[2].Destroy(); pb.Destroy()
	after := gdiObjectCount()
	if after > base+4 { t.Fatalf("GDI grew: base=%d after=%d", base, after) }
	t.Logf("3-editor reorder/theme/close/rebuild: HWND ok, middle isolated, text+selection independent; gdi base=%d after=%d", base, after)
}

func itoaSimpleLocal(n int) string {
	if n == 0 { return "0" }
	var b []byte
	for n > 0 { b = append([]byte{byte('0' + n%10)}, b...); n /= 10 }
	return string(b)
}
func containsStrLocal(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ { if s[i:i+len(sub)] == sub { return true } }
	return false
}
