package result

import (
	"fmt"
	"testing"

	"opstool/internal/core"
)

func BenchmarkNight30C20PureSort(b *testing.B) {
	snapshot := buildNight30PureWide()
	keys := []SortKey{{Column: 0}, {Column: 1, Desc: true}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		view := New(snapshot)
		if err := view.Sort(keys); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkNight30C20PureRangeFilter(b *testing.B) {
	snapshot := buildNight30PureWide()
	filters := []Filter{{Column: 1, Op: OpGt, Value: "100.5"}, {Column: 1, Op: OpLt, Value: "900"}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		view := New(snapshot)
		if err := view.Filter(filters); err != nil {
			b.Fatal(err)
		}
	}
}

func buildNight30PureWide() *core.ResultSnapshot {
	const rows, cols = 10_000, 20
	columns := make([]core.Column, cols)
	for i := range columns {
		columns[i] = core.Column{Name: fmt.Sprintf("c%d", i), TypeName: "numeric"}
	}
	out := &core.ResultSnapshot{Columns: columns, Rows: make([]core.Row, rows)}
	for r := range out.Rows {
		row := make(core.Row, cols)
		for c := range row {
			text := fmt.Sprintf("%d.%03d", (r*31+c*7)%1000, (r+c)%1000)
			row[c] = core.Cell{Value: text, Text: text}
		}
		out.Rows[r] = row
	}
	return out
}
