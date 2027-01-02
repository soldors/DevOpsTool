package host

import (
	"fmt"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

func p36BenchTreeNodes(n int) []AccessibilityTreeNode {
	out := make([]AccessibilityTreeNode, 0, n+1)
	out = append(out, AccessibilityTreeNode{
		ID: 1, ParentID: 0, Role: AccessibilityRoleGroup, Name: "分组", Enabled: true,
		Rect: gfx.Rect{Left: 0, Top: 0, Right: 600, Bottom: 400},
	})
	for i := 0; i < n; i++ {
		out = append(out, AccessibilityTreeNode{
			ID: WidgetID(100 + i), ParentID: 1, Role: AccessibilityRoleButton,
			Name: fmt.Sprintf("按钮-%d", i), Enabled: i%7 != 0, Focusable: true,
			Rect: gfx.Rect{Left: int32(10 + (i%8)*60), Top: int32(40 + (i/8)*30), Right: int32(60 + (i%8)*60), Bottom: int32(64 + (i/8)*30)},
		})
	}
	return out
}

// BenchmarkP36SemanticsModes compares disabled (legacy root-only) vs enabled tree paths.
func BenchmarkP36SemanticsModes(b *testing.B) {
	clip := gfx.Rect{Left: 0, Top: 0, Right: 640, Bottom: 480}
	b.Run("disabled-root-only", func(b *testing.B) {
		p := win32.NewSimpleProvider(1001, &win32.UIARootInput{Name: "根", Enabled: true})
		defer p.Release()
		in := &win32.UIARootInput{Name: "根", Enabled: true, Focused: true}
		b.ReportAllocs()
		for b.Loop() {
			p.StoreRoot(1001, in)
		}
	})
	for _, n := range []int{16, 64} {
		nodes := p36BenchTreeNodes(n)
		b.Run(fmt.Sprintf("enabled-build-and-store-%d", n), func(b *testing.B) {
			p := win32.NewFragmentRootProvider(1001, &win32.UIARootInput{Name: "根", Enabled: true})
			defer p.Release()
			rootRect := win32.Rect{Left: 0, Top: 0, Right: 640, Bottom: 480}
			b.ReportAllocs()
			for b.Loop() {
				inputs := buildTreeInputs(nodes, true, nil, clip, clip, false, gfx.Rect{}, 100, 200, 101)
				p.StoreTree(rootRect, 101, inputs)
			}
		})
	}
}

// BenchmarkP36TableSourceCounts compares pure node-input conversion at fixed viewport size
// for logical data totals 1,000 vs 1,000,000 (tree build never scans logical rows).
func BenchmarkP36TableSourceCounts(b *testing.B) {
	clip := gfx.Rect{Left: 0, Top: 0, Right: 900, Bottom: 600}
	for _, total := range []int{1000, 1000000} {
		b.Run(fmt.Sprintf("logicalRows%d-fixedViewport", total), func(b *testing.B) {
			// Fixed materialized tree slice representing one table + visible window of cells.
			nodes := []AccessibilityTreeNode{{
				ID: 9000, Role: AccessibilityRoleTable, Name: "数据表", Enabled: true,
				Rect: gfx.Rect{Left: 10, Top: 10, Right: 880, Bottom: 590},
				Grid: &AccessibilityGridMeta{RowCount: total, ColumnCount: 6},
			}}
			for r := 0; r < 16; r++ {
				absRow := 400 + r
				rowID := WidgetID(10000 + r)
				nodes = append(nodes, AccessibilityTreeNode{
					ID: rowID, ParentID: 9000, Role: AccessibilityRoleRow, Name: "行标签", Enabled: true,
					Rect:      gfx.Rect{Left: 10, Top: int32(40 + r*30), Right: 880, Bottom: int32(68 + r*30)},
					SizeOfSet: total, PositionInSet: absRow + 1,
				})
				for c := 0; c < 6; c++ {
					nodes = append(nodes, AccessibilityTreeNode{
						ID: WidgetID(20000 + r*16 + c), ParentID: rowID, Role: AccessibilityRoleCell,
						Name: "格标签", Enabled: true,
						Rect:     gfx.Rect{Left: int32(10 + c*140), Top: int32(40 + r*30), Right: int32(150 + c*140), Bottom: int32(68 + r*30)},
						GridItem: &AccessibilityGridItemMeta{Row: absRow, Column: c, RowSpan: 1, ColumnSpan: 1, GridID: 9000},
					})
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				_ = buildTreeInputs(nodes, true, nil, clip, clip, false, gfx.Rect{}, 0, 0, 0)
			}
		})
	}
}
