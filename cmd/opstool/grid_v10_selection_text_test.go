package main

// 选中单元格时文字必须仍然可见（选区底色不得覆盖文字）。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV10SelectedCellKeepsText(t *testing.T) {
	d, s := gridFixture(t, 12, 6)
	edge := d.px(1100)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: d.px(700)})
	s.view.selMode = selCell
	s.view.selRow, s.view.selCol = 1, 1
	d.hits.reset()
	d.paintResults(surface.dc, d.layout)
	var cell wapi.RECT
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "cell" && h.action.n == 1 && h.action.a == s.result.columns[1].key {
			cell, found = h.rect, true
			break
		}
	}
	if !found {
		t.Fatal("未找到选中单元格命中")
	}
	dark := 0
	for y := int(cell.Top); y < int(cell.Bottom); y++ {
		for x := int(cell.Left); x < int(cell.Right); x++ {
			v := pixels[y*int(edge)+x] & 0xFFFFFF
			// 文字为深色（非背景/非浅紫选区底）。
			if ((v>>16)&0xFF) < 120 && ((v>>8)&0xFF) < 120 && (v&0xFF) < 120 {
				dark++
			}
		}
	}
	if dark < 10 {
		t.Fatalf("选中单元格文字消失（暗像素 %d）", dark)
	}
}
