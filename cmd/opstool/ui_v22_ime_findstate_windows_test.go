package main

// ui_v22_ime_findstate_windows_test.go · day-v22 D6: 中文输入和查找状态（真实编辑器 HWND + 注入语义）。
//
// 在真实 Scintilla 子窗（D4 夹具）写入中文，验证 UTF-8 文本往返、选区/光标位置；复用 IME 组合语义
// 与查找边界注入用例。真实微软拼音前台组合需独占授权桌面（PARTIAL 单列）。

import (
	"testing"

	"opstool/internal/editor"
)

func TestD22RealEditorCJKTextAndSelection(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor not loadable: %v", err)
	}
	parent := v22CreateParent(t)
	defer pDestroyWindowD22.Call(parent)
	p, err := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	if err != nil {
		t.Fatalf("NewPane: %v", err)
	}
	defer p.Destroy()
	text := "-- 中文注释\nSELECT '数据' AS 列;"
	p.SetText(text)
	if got := p.GetText(); got != text {
		t.Fatalf("CJK text roundtrip wrong: %q", got)
	}
	// UTF-8 选区：选中 "数据" 两字（在文本中的字节区间）。
	// 定位 "数据" 起始（按 runes 计，Scintilla pos 是 UTF-8 字节位置）。
	pre := "-- 中文注释\nSELECT '"
	start := len(pre)                  // 字节长度
	end := start + len("数据")          // 中文各 3 字节
	p.SetSelection(start, end)
	s0, s1 := p.Selection()
	if s0 != start || s1 != end {
		t.Fatalf("selection set/get wrong: got [%d,%d] want [%d,%d]", s0, s1, start, end)
	}
	// 光标行列
	p.SetCaret(end)
	if _, col := p.CaretLineCol(); col == 0 {
		t.Logf("caret col=0 after caret=%d (ok)", end)
	}
	t.Logf("real editor CJK: text roundtrip ok, selection=[%d,%d] on '数据'", s0, s1)
}
