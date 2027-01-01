package widget

import (
	"strconv"
	"strings"
	"testing"
)

type p29VolumeSource struct {
	total int
	vals  []string
}

func (s *p29VolumeSource) RowKey(i int) uint64 { return uint64(i) + 1 }
func (s *p29VolumeSource) CellText(i int, col uint64) string {
	return s.vals[(i+int(col))%len(s.vals)]
}

func BenchmarkP29FilterRebuild(b *testing.B) {
	filters, err := CompileColumnFilters([]ColumnFilter{{Column: 2, Text: "needle", Mode: FilterContains}})
	if err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		total int
	}{
		{"1k-rows", 1_000},
		{"100k-rows", 100_000},
	} {
		b.Run(tc.name, func(b *testing.B) {
			src := &p29VolumeSource{
				total: tc.total,
				vals:  []string{"普通值", "needle", "中文文本", "alpha", "beta", "gamma", "delta", "omega"},
			}
			var v TableView
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				v.ResetFiltered(src, src.total, filters, nil, nil)
				if v.Count() == 0 {
					b.Fatal("fixture filter missed")
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(tc.total), "source-rows")
			b.ReportMetric(float64(v.Count()), "matches/op")
		})
	}
}

func BenchmarkP29LayoutRestore(b *testing.B) {
	for _, tc := range []struct {
		name string
		cols int
	}{
		{"8-columns", 8},
		{"256-columns", 256},
	} {
		b.Run(tc.name, func(b *testing.B) {
			cols := make([]Column, tc.cols)
			for i := range cols {
				cols[i] = Column{Key: uint64(i + 1), Label: "列" + strconv.Itoa(i+1), Width: int32(60 + i%80), MinWidth: 32}
			}
			layout := SaveTableLayout(cols, 2, uint64(tc.cols), 1)
			// Store layout outside the timed loop; each iteration restores the
			// same validated snapshot into a live column slice.
			work := append([]Column(nil), cols...)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := RestoreTableLayout(work, layout); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(tc.cols), "columns/op")
		})
	}
}

type p29BenchBatchSource struct {
	rows, cols int
	values     []string
	version    uint64
}

func newP29BenchBatchSource(rows, cols int) *p29BenchBatchSource {
	values := make([]string, rows*cols)
	for i := range values {
		values[i] = "v" + strconv.Itoa(i%97)
	}
	return &p29BenchBatchSource{rows: rows, cols: cols, values: values, version: 1}
}

func (s *p29BenchBatchSource) RowKey(i int) uint64 { return uint64(i) + 1 }
func (s *p29BenchBatchSource) CellText(i int, col uint64) string {
	if i < 0 || i >= s.rows || col == 0 || int(col) > s.cols {
		return ""
	}
	return s.values[i*s.cols+int(col)-1]
}
func (s *p29BenchBatchSource) TableVersion() uint64 { return s.version }
func (s *p29BenchBatchSource) ApplyTableBatch(version uint64, edits []TableBatchEdit) error {
	if version != s.version {
		return ErrBatchStale
	}
	for _, e := range edits {
		if e.Row == 0 || e.Column == 0 || int(e.Row) > s.rows || int(e.Column) > s.cols {
			return ErrBatchConflict
		}
		if s.values[(int(e.Row)-1)*s.cols+int(e.Column)-1] != e.Old {
			return ErrBatchConflict
		}
	}
	for _, e := range edits {
		s.values[(int(e.Row)-1)*s.cols+int(e.Column)-1] = e.New
	}
	s.version++
	return nil
}

func p29BenchRect(b *testing.B, rows, cols int) (*p29BenchBatchSource, *Table, *CellSelection) {
	b.Helper()
	src := newP29BenchBatchSource(rows, cols)
	tableCols := make([]Column, cols)
	for i := range tableCols {
		tableCols[i] = Column{Key: uint64(i + 1), Label: strconv.Itoa(i + 1), Width: 80}
	}
	var sel CellSelection
	sel.setCell(1, 1, 0)
	sel.extendCell(uint64(rows), uint64(cols), rows-1)
	tab := &Table{CellSelection: &sel, Editor: &CellEditor{}}
	return src, tab, &sel
}

func benchmarkP29RectValidate(b *testing.B, rows, cols int) {
	src, tab, _ := p29BenchRect(b, rows, cols)
	tableCols := make([]Column, cols)
	for i := range tableCols {
		tableCols[i] = Column{Key: uint64(i + 1), Label: strconv.Itoa(i + 1), Width: 80}
	}
	editor := &TableBatchEditor{Limits: TableTextLimits{MaxBytes: 1 << 20, MaxRows: 256, MaxCols: 256, MaxCells: 4096}}
	req, err := editor.Capture(tab, src, rows, tableCols)
	if err != nil {
		b.Fatal(err)
	}
	var text strings.Builder
	for r := 0; r < rows; r++ {
		if r > 0 {
			text.WriteString("\r\n")
		}
		for c := 0; c < cols; c++ {
			if c > 0 {
				text.WriteByte('\t')
			}
			text.WriteString("新值")
		}
	}
	raw := text.String()
	limits := editor.Limits
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		grid, err := ParseTableTSV(raw, limits)
		if err != nil {
			b.Fatal(err)
		}
		plan, err := editor.buildPlan(tab, src, src, rows, tableCols, req.topRowIndex, req.topColPos,
			len(grid), len(grid[0]), req.version, limits, func(r, c int) string { return grid[r][c] })
		if err != nil || len(plan.edits) != rows*cols {
			b.Fatalf("plan failed: edits=%d err=%v", len(plan.edits), err)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(rows*cols), "cells/op")
	b.ReportMetric(float64(len(raw)), "input-bytes")
}

func BenchmarkP29RectValidate(b *testing.B) {
	b.Run("16-cells", func(b *testing.B) { benchmarkP29RectValidate(b, 4, 4) })
	b.Run("1024-cells", func(b *testing.B) { benchmarkP29RectValidate(b, 32, 32) })
}

func BenchmarkP29BatchApply(b *testing.B) {
	for _, tc := range []struct {
		name       string
		rows, cols int
	}{
		{"4-cells", 2, 2},
		{"1024-cells", 32, 32},
	} {
		b.Run(tc.name, func(b *testing.B) {
			src := newP29BenchBatchSource(tc.rows, tc.cols)
			tableCols := make([]Column, tc.cols)
			for i := range tableCols {
				tableCols[i] = Column{Key: uint64(i + 1), Label: strconv.Itoa(i + 1), Width: 80}
			}
			var sel CellSelection
			sel.setCell(1, 1, 0)
			sel.extendCell(uint64(tc.rows), uint64(tc.cols), tc.rows-1)
			tab := &Table{CellSelection: &sel, Editor: &CellEditor{}}
			editor := &TableBatchEditor{}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := editor.Fill(tab, src, tc.rows, tableCols, "批量值"); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(tc.rows*tc.cols), "cells/op")
		})
	}
}

func BenchmarkP29UndoRedo(b *testing.B) {
	for _, tc := range []struct {
		name       string
		rows, cols int
	}{
		{"4-cells", 2, 2},
		{"1024-cells", 32, 32},
	} {
		b.Run(tc.name, func(b *testing.B) {
			src := newP29BenchBatchSource(tc.rows, tc.cols)
			tableCols := make([]Column, tc.cols)
			for i := range tableCols {
				tableCols[i] = Column{Key: uint64(i + 1), Label: strconv.Itoa(i + 1), Width: 80}
			}
			var sel CellSelection
			sel.setCell(1, 1, 0)
			sel.extendCell(uint64(tc.rows), uint64(tc.cols), tc.rows-1)
			tab := &Table{CellSelection: &sel, Editor: &CellEditor{}}
			var history TableHistory
			history.MaxSteps = 8
			history.MaxBytes = 1 << 20
			editor := &TableBatchEditor{History: &history}
			if _, err := editor.Fill(tab, src, tc.rows, tableCols, "撤销目标"); err != nil {
				b.Fatal(err)
			}
			peakHistory := history.Bytes()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var err error
				if i%2 == 0 {
					_, err = editor.Undo(tab, src, tc.rows, tableCols)
				} else {
					_, err = editor.Redo(tab, src, tc.rows, tableCols)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(tc.rows*tc.cols), "cells/op")
			b.ReportMetric(float64(peakHistory), "history-bytes/op")
			b.ReportMetric(float64(history.Bytes()), "live-history-bytes")
		})
	}
}
