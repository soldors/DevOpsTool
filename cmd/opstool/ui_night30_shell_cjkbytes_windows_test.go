package main

// ui_night30_shell_cjkbytes_windows_test.go · night-v30 D40: Scintilla CJK 字节行。
//
// 合成补充平面字符、反向选区、多行窗口：按原字节操作后文本一致、选区端点正确、首可见行保持。真实子窗。
import (
	"testing"

	"opstool/internal/editor"
)

func TestN30ScintillaCJKBytes(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor not loadable: %v", err) }
	parent := v22CreateParent(t)
	p, err := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	if err != nil { t.Fatalf("NewPane: %v", err) }
	defer p.Destroy()
	text := "第一行𝕏😀\n第二行中文\n第三行 end"
	p.SetText(text)
	if p.GetText() != text { t.Fatalf("text roundtrip mismatch") }
	// 反向选区覆盖补充平面区间
	s := byteIdxN30(text, "𝕏😀")
	if s < 0 { t.Fatalf("supplementary not found") }
	e := s + len("𝕏😀")
	p.SetSelection(e, s) // 反向
	a, c := p.SelectionEndpoints()
	if a != e || c != s { t.Fatalf("reverse selection endpoints wrong: a=%d c=%d", a, c) }
	// 设置首可见行
	p.SetFirstVisibleLine(1)
	if p.GetText() != text { t.Fatalf("text changed after ops") }
	if p.FirstVisibleLine() != 1 { t.Fatalf("firstVisible not kept") }
}
