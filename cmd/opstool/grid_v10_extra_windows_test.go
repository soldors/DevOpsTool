package main

// v10 补充交互：列宽自适应、框选拖拽、单元格完整内容。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV10AutoFitColumn(t *testing.T) {
	d, s := gridFixture(t, 20, 3)
	paint := func() {
		surface, _, ok := newIconBitmap(0, d.px(1100))
		if !ok {
			t.Skip("no DIB")
		}
		d.hits.reset()
		d.paintResults(surface.dc, d.layout)
		surface.release()
	}
	paint()
	key := s.result.columns[1].key
	before := d.lastColWidths[key]
	d.autoFitColumn(key)
	if s.view.colWidths[key] <= 0 {
		t.Fatal("自适应列宽未写入")
	}
	if s.view.colWidths[key] == before && before != 0 {
		t.Fatalf("列宽未变化: %d", before)
	}
}

func TestV10DragRangeSelection(t *testing.T) {
	d, s := gridFixture(t, 10, 4)
	surface, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1100), Bottom: d.px(720)})
	d.hits.reset()
	d.paintResults(surface.dc, d.layout)
	var cells []wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "cell" {
			cells = append(cells, h.rect)
			_ = h
		}
	}
	if len(cells) < 4 {
		t.Fatalf("单元格命中不足: %d", len(cells))
	}
	// 模拟从第一个格子拖到第四个格子。
	start := cells[0]
	end := cells[3]
	d.onMouseDown(uintptr((start.Left+start.Right)/2) | uintptr((start.Top+start.Bottom)/2)<<16)
	if !d.gridSelecting {
		t.Fatal("未进入框选拖拽")
	}
	// 目标点按行/列定位：直接构造该格中心。
	pt := wapi.POINT{X: (end.Left + end.Right) / 2, Y: (end.Top + end.Bottom) / 2}
	d.onMouseMove(uintptr(pt.X) | uintptr(pt.Y)<<16)
	if s.view.selMode != selRange {
		t.Fatalf("框选模式=%d", s.view.selMode)
	}
	if s.view.selRow == s.view.selAnchorRow && s.view.selCol == s.view.selAnchorCol {
		t.Fatal("框选终点与锚点相同")
	}
	d.onMouseUp(uintptr(pt.X) | uintptr(pt.Y)<<16)
	if d.gridSelecting {
		t.Fatal("框选未复位")
	}
}

func TestV10CellValueView(t *testing.T) {
	d, s := gridFixture(t, 5, 3)
	key := s.result.columns[0].key
	text := s.result.rows[0][key]
	d.openCellValue(text)
	if d.cellViewText != text {
		t.Fatalf("气泡文本=%q", d.cellViewText)
	}
	if len(d.cellViewLines) == 0 || !strings.Contains(strings.Join(d.cellViewLines, ""), text) {
		t.Fatalf("气泡换行内容错误: %v", d.cellViewLines)
	}
}
