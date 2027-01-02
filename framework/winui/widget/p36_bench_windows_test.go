package widget

import (
	"fmt"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// BenchmarkP36TableTreeNodes compares fixed-viewport Table.AccessibilityTreeNodes cost
// across logical row totals (1,000 vs 1,000,000) and label modes. Uses pre-populated
// drawn viewport metadata only (0 CellText / 0 RowKey source callbacks per build).
func BenchmarkP36TableTreeNodes(b *testing.B) {
	cols := []Column{
		{Key: 1, Label: "列一", Width: 120},
		{Key: 2, Label: "列二", Width: 120},
		{Key: 3, Label: "列三", Width: 120, Hidden: true},
		{Key: 4, Label: "列四", Width: 140},
	}
	tbl := &Table{
		view: gfx.Rect{Left: 0, Top: 0, Right: 600, Bottom: 400},
		body: gfx.Rect{Left: 0, Top: 32, Right: 600, Bottom: 400},
		line: 28,
		columns: []visibleColumn{
			{box: gfx.Rect{Left: 0, Top: 0, Right: 120, Bottom: 32}, index: 0, colPos: 0, key: 1},
			{box: gfx.Rect{Left: 120, Top: 0, Right: 240, Bottom: 32}, index: 1, colPos: 1, key: 2},
			{box: gfx.Rect{Left: 240, Top: 0, Right: 380, Bottom: 32}, index: 3, colPos: 2, key: 4},
		},
		rows: make(map[host.WidgetID]visibleRow, 20),
	}
	for i := 0; i < 20; i++ {
		tbl.rows[host.WidgetID(1000+i)] = visibleRow{
			key: uint64(50000 + i), index: 5000 + i, top: int32(32 + i*19),
		}
	}
	labels := TableAccessibilityLabels{
		RowName: func(viewRow int, rowKey uint64) string { return fmt.Sprintf("行-%d", rowKey) },
		CellName: func(viewRow, colPos int, rowKey, colKey uint64) string {
			return fmt.Sprintf("格-%d-%d", rowKey, colKey)
		},
	}
	for _, total := range []int{1000, 1_000_000} {
		b.Run(fmt.Sprintf("customLabels-rows%d", total), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				nodes := tbl.AccessibilityTreeNodes(8800, 0, "百万表", true, cols, total, labels)
				if len(nodes) == 0 {
					b.Fatal("empty nodes")
				}
			}
		})
		b.Run(fmt.Sprintf("indexLabels-rows%d", total), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				nodes := tbl.AccessibilityTreeNodes(8800, 0, "百万表", true, cols, total, TableAccessibilityLabels{})
				if len(nodes) == 0 {
					b.Fatal("empty nodes")
				}
			}
		})
	}
}
