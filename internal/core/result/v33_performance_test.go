package result

import (
	"fmt"
	"reflect"
	"sort"
	"testing"

	"opstool/internal/core"
)

func TestV33C3486WidePerformance(t *testing.T) {
	keys := []SortKey{{Column: 0}, {Column: 1, Desc: true}}
	filters := []Filter{{Column: 5, Op: OpGe, Value: "100"}, {Column: 5, Op: OpLt, Value: "900"}}

	t.Run("C3486", func(t *testing.T) {
		snapshot := v33PerformanceSnapshot(1000)
		legacy := v33Benchmark(func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				view := New(snapshot)
				if err := v33SortLegacy(view, keys); err != nil {
					b.Fatal(err)
				}
				if err := v33FilterLegacy(view, filters); err != nil {
					b.Fatal(err)
				}
				v33ReadPages(view)
			}
		})
		current := v33Benchmark(func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				view := New(snapshot)
				if err := view.Sort(keys); err != nil {
					b.Fatal(err)
				}
				if err := view.Filter(filters); err != nil {
					b.Fatal(err)
				}
				v33ReadPages(view)
			}
		})
		v33AssertBenchmarkOrder(t, snapshot, keys, filters)
		v33LogBenchmark(t, "thousand-row baseline", legacy, current)
	})

	t.Run("C3487", func(t *testing.T) {
		snapshot := v33PerformanceSnapshot(10_000)
		legacy := v33Benchmark(func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				view := New(snapshot)
				if err := v33SortLegacy(view, keys); err != nil {
					b.Fatal(err)
				}
			}
		})
		current := v33Benchmark(func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				view := New(snapshot)
				if err := view.Sort(keys); err != nil {
					b.Fatal(err)
				}
			}
		})
		v33AssertBenchmarkOrder(t, snapshot, keys, nil)
		v33LogBenchmark(t, "ten-thousand-row sort", legacy, current)
	})

	t.Run("C3488", func(t *testing.T) {
		snapshot := v33PerformanceSnapshot(10_000)
		legacy := v33Benchmark(func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				view := New(snapshot)
				if err := v33FilterLegacy(view, filters); err != nil {
					b.Fatal(err)
				}
			}
		})
		current := v33Benchmark(func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				view := New(snapshot)
				if err := view.Filter(filters); err != nil {
					b.Fatal(err)
				}
			}
		})
		v33AssertBenchmarkOrder(t, snapshot, nil, filters)
		v33LogBenchmark(t, "ten-thousand-row filter", legacy, current)
	})

	t.Run("C3489", func(t *testing.T) {
		snapshot := v33PerformanceSnapshot(10_000)
		view := New(snapshot)
		if err := view.Sort(keys); err != nil {
			t.Fatal(err)
		}
		legacy := v33Benchmark(func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				v33ReadPages(view)
			}
		})
		current := v33Benchmark(func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				v33ReadPages(view)
			}
		})
		v33AssertBenchmarkOrder(t, snapshot, keys, nil)
		v33LogBenchmark(t, "repeated paging", legacy, current)
	})

	t.Run("C3490", func(t *testing.T) {
		snapshot := v33PerformanceSnapshot(1000)
		legacy := v33Benchmark(func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				for j := 0; j < 8; j++ {
					view := New(snapshot)
					if err := v33SortLegacy(view, keys); err != nil {
						b.Fatal(err)
					}
					view.Reset()
					_ = view.Page(0, 50)
				}
			}
		})
		current := v33Benchmark(func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				for j := 0; j < 8; j++ {
					view := New(snapshot)
					if err := view.Sort(keys); err != nil {
						b.Fatal(err)
					}
					view.Reset()
					_ = view.Page(0, 50)
				}
			}
		})
		v33AssertBenchmarkOrder(t, snapshot, keys, nil)
		v33LogBenchmark(t, "continuous view replacement", legacy, current)
	})
}

func v33Benchmark(fn func(*testing.B)) testing.BenchmarkResult {
	return testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		fn(b)
	})
}

func v33LogBenchmark(t *testing.T, name string, legacy, current testing.BenchmarkResult) {
	t.Helper()
	t.Logf("%s legacy ns/op=%d B/op=%d allocs/op=%d; current ns/op=%d B/op=%d allocs/op=%d; speedup=%.2fx",
		name, legacy.NsPerOp(), legacy.AllocedBytesPerOp(), legacy.AllocsPerOp(),
		current.NsPerOp(), current.AllocedBytesPerOp(), current.AllocsPerOp(),
		float64(legacy.NsPerOp())/float64(current.NsPerOp()))
}

func v33AssertBenchmarkOrder(t *testing.T, snapshot *core.ResultSnapshot, keys []SortKey, filters []Filter) {
	t.Helper()
	legacy := New(snapshot)
	current := New(snapshot)
	if err := v33SortLegacy(legacy, keys); err != nil {
		t.Fatal(err)
	}
	if err := current.Sort(keys); err != nil {
		t.Fatal(err)
	}
	if err := v33FilterLegacy(legacy, filters); err != nil {
		t.Fatal(err)
	}
	if err := current.Filter(filters); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(legacy.order, current.order) {
		t.Fatalf("optimized order differs from legacy: legacy=%v current=%v", legacy.order, current.order)
	}
	legacySubset, currentSubset := New(snapshot), New(snapshot)
	subsetFilter := []Filter{{Column: 0, Op: OpIsNotNull}}
	if err := v33FilterLegacy(legacySubset, subsetFilter); err != nil {
		t.Fatal(err)
	}
	if err := currentSubset.Filter(subsetFilter); err != nil {
		t.Fatal(err)
	}
	if err := v33SortLegacy(legacySubset, keys); err != nil {
		t.Fatal(err)
	}
	if err := currentSubset.Sort(keys); err != nil {
		t.Fatal(err)
	}
	secondKeys := []SortKey{{Column: 1}, {Column: 0, Desc: true}}
	if err := v33SortLegacy(legacySubset, secondKeys); err != nil {
		t.Fatal(err)
	}
	if err := currentSubset.Sort(secondKeys); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(legacySubset.order, currentSubset.order) {
		t.Fatalf("filtered re-sort differs from legacy: legacy=%v current=%v", legacySubset.order, currentSubset.order)
	}
	for pos, row := range current.Rows() {
		if row.RowID != RowID(row.Index) || row.Index < 0 || row.Index >= len(snapshot.Rows) {
			t.Fatalf("identity drifted at position %d: %+v", pos, row)
		}
	}
}

func v33ReadPages(view *View) {
	for offset := 0; offset < view.Total(); offset += 257 {
		page := view.Page(offset, 64)
		for _, row := range page {
			if row.RowID != RowID(row.Index) {
				panic("page identity drift")
			}
		}
	}
}

func v33PerformanceSnapshot(rowCount int) *core.ResultSnapshot {
	columns := make([]core.Column, 20)
	for i := range columns {
		typeName := "int4"
		switch i {
		case 0:
			typeName = "int8"
		case 1:
			typeName = "numeric"
		case 2:
			typeName = "timestamptz"
		case 19:
			typeName = "text"
		}
		columns[i] = core.Column{Name: fmt.Sprintf("c%d", i), TypeName: typeName}
	}
	values := []string{
		"0.1", "0.10000000000000001", "9007199254740992", "9007199254740993",
		"1e100", "-2", "NaN", "Inf", "", "oops", "2..", "1p4",
		"1e9223372036854775808", "-1e-9223372036854775809", "0.1", "10",
	}
	times := []string{
		"2024-01-01T00:00:00Z", "2024-01-01T08:00:00+08:00", "2024-01-02 00:00:00",
		"2024-01-01 00:00:00.123456", "invalid-time", "",
	}
	rows := make([]core.Row, rowCount)
	for r := range rows {
		row := make(core.Row, len(columns))
		if r%97 != 0 {
			row[0] = c6Cell(fmt.Sprintf("%d", int64(9007199254740992)+int64(r%4)))
			row[1] = c6Cell(values[r%len(values)])
		}
		row[2] = c6Cell(times[r%len(times)])
		for c := 3; c < len(columns)-1; c++ {
			row[c] = c6Cell(fmt.Sprintf("%d", (r*31+c*7)%1000))
		}
		row[len(columns)-1] = c6Cell(fmt.Sprintf("r%05d", r))
		rows[r] = row
	}
	return &core.ResultSnapshot{Columns: columns, Rows: rows}
}

func v33SortLegacy(view *View, keys []SortKey) error {
	for _, key := range keys {
		if key.Column < 0 || key.Column >= len(view.snap.Columns) {
			return core.NewError(core.ErrInvalid, "result.sort", "排序列不存在", nil)
		}
	}
	typeName := func(column int) string {
		if column < len(view.snap.Columns) {
			return view.snap.Columns[column].TypeName
		}
		return ""
	}
	sort.SliceStable(view.order, func(x, y int) bool {
		a, b := view.snap.Rows[view.order[x]], view.snap.Rows[view.order[y]]
		for _, key := range keys {
			cmp := CompareCells(cellAt(a, key.Column), cellAt(b, key.Column), typeName(key.Column))
			if cmp == 0 {
				continue
			}
			if key.Desc {
				return cmp > 0
			}
			return cmp < 0
		}
		return false
	})
	return nil
}

func v33FilterLegacy(view *View, filters []Filter) error {
	for _, filter := range filters {
		if filter.Column < 0 || filter.Column >= len(view.snap.Columns) {
			return core.NewError(core.ErrInvalid, "result.filter", "筛选取不存在", nil)
		}
	}
	typeName := func(column int) string {
		if column < len(view.snap.Columns) {
			return view.snap.Columns[column].TypeName
		}
		return ""
	}
	kept := view.order[:0]
	for _, rowIndex := range view.order {
		matched := true
		for _, filter := range filters {
			if !MatchCell(cellAt(view.snap.Rows[rowIndex], filter.Column), typeName(filter.Column), filter) {
				matched = false
				break
			}
		}
		if matched {
			kept = append(kept, rowIndex)
		}
	}
	view.order = kept
	return nil
}
