package result

import (
	"fmt"
	"testing"

	"opstool/internal/core"
)

func TestDay27C6MixedFixtureAssertions(t *testing.T) {
	snapshot := buildDay27C6MixedWide()
	if got := snapshot.Rows[1][1].Text; got != "0.10000000000000001" {
		t.Fatalf("precise fixture = %q", got)
	}
	if CompareCells(c6Cell("9007199254740993"), c6Cell("9007199254740992"), "numeric") != 1 {
		t.Fatal("adjacent bigint precision lost")
	}
	if CompareCells(c6Cell("0.10000000000000001"), c6Cell("0.1"), "numeric") != 1 {
		t.Fatal("high precision decimal order lost")
	}
	if CompareCells(c6Cell("2"), c6Cell("NaN"), "numeric") != -1 {
		t.Fatal("invalid numeric class order lost")
	}
	if CompareCells(c6Cell("1e9223372036854775808"), c6Cell("2000e9223372036854775807"), "numeric") != -1 {
		t.Fatal("extreme exponent order lost")
	}
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}, {Column: 1, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]Filter{{Column: 5, Op: OpLt, Value: "500"}}); err != nil {
		t.Fatal(err)
	}
	for _, row := range view.Rows() {
		if row.RowID != RowID(row.Index) || row.Index < 0 || row.Index >= len(snapshot.Rows) {
			t.Fatalf("row identity changed: %+v", row)
		}
	}
}

func BenchmarkDay27C6MixedSort(b *testing.B) {
	snapshot := buildDay27C6MixedWide()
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

func BenchmarkDay27C6MixedRangeFilter(b *testing.B) {
	snapshot := buildDay27C6MixedWide()
	filters := []Filter{{Column: 1, Op: OpGt, Value: "0.1"}, {Column: 1, Op: OpLt, Value: "1e100"}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		view := New(snapshot)
		if err := view.Filter(filters); err != nil {
			b.Fatal(err)
		}
	}
}

func buildDay27C6MixedWide() *core.ResultSnapshot {
	values := []string{
		"0.1", "0.10000000000000001", "9007199254740992", "9007199254740993",
		"1e100", "-2", "NaN", "Inf", "", "oops", "2..", "1p4",
		"1e9223372036854775808", "-1e-9223372036854775809", "0.1", "10",
	}
	columns := make([]core.Column, c6Cols)
	for i := range columns {
		columns[i] = core.Column{Name: fmt.Sprintf("c%d", i), TypeName: "int4"}
	}
	columns[0].TypeName = "int8"
	columns[1].TypeName = "numeric"
	columns[c6Cols-1].TypeName = "text"
	rows := make([]core.Row, c6Rows)
	for r := range rows {
		row := make(core.Row, c6Cols)
		row[0] = c6Cell(fmt.Sprintf("%d", int64(9007199254740992)+int64(r%4)))
		if r%97 == 0 {
			row[1] = core.Cell{}
		} else {
			row[1] = c6Cell(values[r%len(values)])
		}
		for c := 2; c < c6Cols-1; c++ {
			row[c] = c6Cell(fmt.Sprintf("%d", (r*31+c*7)%1000))
		}
		row[c6Cols-1] = c6Cell(fmt.Sprintf("r%05d", r))
		rows[r] = row
	}
	return &core.ResultSnapshot{Columns: columns, Rows: rows}
}
