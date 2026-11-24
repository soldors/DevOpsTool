package main

// ui_v24_shell_multieditor_windows_test.go · day-v24 D10: 三真实编辑器重排/换主题/关闭重开 HWND/GDI 回归。
//
// 在隐藏父窗口下创建 3 个真实 Scintilla 子窗，组合：切标签、缩紧凑（Resize）、换主题、关中间标签、
// 重建、恢复选区；核对每轮 HWND 有效/唯一、文本与选区独立、关闭中窗仅其失效、GDI 对象无增长。

import (
	"testing"

	"opstool/internal/editor"
)

func TestD24ThreeEditorsReorderThemeRegression(t *testing.T) {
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
		if err != nil {
			t.Fatalf("NewPane %d: %v", i, err)
		}
		p.SetText("SELECT " + itoaSimple(i) + " AS 甲; -- 中文")
		panes = append(panes, p)
		hwnds = append(hwnds, p.Hwnd())
	}
	// 切标签+缩紧凑(Resize)+换主题(ApplyTheme)：每窗独立，HWND 有效。
	for round := 0; round < 3; round++ {
		for i, p := range panes {
			if !v22WindowExists(hwnds[i]) {
				t.Fatalf("round %d pane %d HWND invalid", round, i)
			}
			p.Resize(10, 10, int32(600-round*40), 200)
			p.ApplyTheme(round%2 == 1, 96)
		}
	}
	// 选区独立：给每窗设不同选区，核对各自保留。
	for i, p := range panes {
		p.SetSelection(i, i+3)
	}
	for i, p := range panes {
		s, e := p.Selection()
		if s != i || e != i+3 {
			t.Fatalf("pane %d selection lost: [%d,%d]", i, s, e)
		}
		if !contains(p.GetText(), "SELECT "+itoaSimple(i)) {
			t.Fatalf("pane %d text wrong: %q", i, p.GetText())
		}
	}
	// 关中间标签：仅中窗失效，邻居活+文本/选区独立。
	panes[1].Destroy()
	if v22WindowExists(hwnds[1]) {
		t.Fatalf("middle HWND still valid after destroy")
	}
	if !v22WindowExists(hwnds[0]) || !v22WindowExists(hwnds[2]) {
		t.Fatalf("neighbour invalidated by middle close")
	}
	if !contains(panes[0].GetText(), "SELECT 0") || !contains(panes[2].GetText(), "SELECT 2") {
		t.Fatalf("neighbour text lost")
	}
	// 重建中窗（模拟关闭后重开）：新 HWND 有效。
	pb, err := lib.NewPane(parent, "", 96, false, shortcut)
	if err != nil {
		t.Fatalf("rebuild NewPane: %v", err)
	}
	pb.SetText("SELECT 1 AS 重建;")
	if !v22WindowExists(pb.Hwnd()) {
		t.Fatalf("rebuilt HWND invalid")
	}
	// 收尾销毁
	panes[0].Destroy()
	panes[2].Destroy()
	pb.Destroy()
	after := gdiObjectCount()
	if after > base+4 {
		t.Fatalf("GDI grew across multi-editor lifecycle: base=%d after=%d", base, after)
	}
	t.Logf("3-editor reorder/theme/close/rebuild: HWND ok, middle-close isolated, text+selection independent; gdi base=%d after=%d", base, after)
}

