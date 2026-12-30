package main

// G86 · 代码呈现回归：13/24 行距（Consolas）、滚动区与编辑可用。

import "testing"

func TestG86CodeLineHeightFrozen(t *testing.T) {
	if uiV4CodeLineH != 24 {
		t.Fatalf("代码行距 %d ≠ 24（ui-design-spec SQL/终端 13/24）", uiV4CodeLineH)
	}
}

func TestG86CodeBlockScrollBounds(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	dc := uintptr(0) // 头测：GDI 调用安全跳过
	text := "line1\nline2\nline3\nline4\nline5"
	r := box(0, 0, int32(d.px(400)), int32(d.px(60))) // 容 2 行（24px 行距）
	// scroll=0：前两行。
	drawCodeBlockScroll(d, dc, d.painter, d.painter.col(), r, text, 0)
	// scroll 越界：钳制到最后一行。
	drawCodeBlockScroll(d, dc, d.painter, d.painter.col(), r, text, 99)
	// 负 scroll：钳制到 0。
	drawCodeBlockScroll(d, dc, d.painter, d.painter.col(), r, text, -5)
}

func TestG86CodeBlockEmptyText(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	drawCodeBlock(d, 0, d.painter, d.painter.col(), box(0, 0, 200, 100), "")
	drawCodeBlock(d, 0, d.painter, d.painter.col(), box(0, 0, 200, 100), "\n\n")
}
