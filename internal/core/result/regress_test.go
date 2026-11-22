package result

// G47 · 宽表回归：10,000×20 筛选稳定序、瞬态内存不驻留。

import (
	"fmt"
	"runtime"
	"testing"

	"opstool/internal/core"
)

func TestRegressionWideTableStableOrder(t *testing.T) {
	const rows, cols = 10_000, 20
	snap := buildWide(rows, cols)
	// 多轮筛选+排序：顺序确定性。
	v1 := New(snap)
	_ = v1.Sort([]SortKey{{Column: 0}, {Column: 1, Desc: true}})
	_ = v1.Filter([]Filter{{Column: 5, Op: OpLt, Value: "500"}})
	seq1 := orderOf(v1)
	for run := 0; run < 3; run++ {
		v := New(snap)
		_ = v.Sort([]SortKey{{Column: 0}, {Column: 1, Desc: true}})
		_ = v.Filter([]Filter{{Column: 5, Op: OpLt, Value: "500"}})
		seq := orderOf(v)
		for i := range seq {
			if seq[i] != seq1[i] {
				t.Fatalf("第 %d 轮顺序漂移: 位置 %d", run, i)
			}
		}
	}
	page := v1.Page(0, 50)
	if len(page) != 50 || page[0].RowID != RowID(seq1[0]) {
		t.Fatal("分页与 RowID 不一致")
	}
}

func orderOf(v *View) []int {
	out := make([]int, 0, v.Total())
	for _, r := range v.Rows() {
		out = append(out, r.Index)
	}
	return out
}

func buildWide(rows, cols int) *core.ResultSnapshot {
	columns := make([]core.Column, cols)
	for c := range columns {
		columns[c] = core.Column{Name: fmt.Sprintf("c%d", c), TypeName: "int4"}
	}
	snapRows := make([]core.Row, rows)
	for r := range snapRows {
		row := make(core.Row, cols)
		for c := range row {
			text := fmt.Sprintf("%d", (r*31+c*7)%1000)
			row[c] = core.Cell{Value: text, Text: text}
		}
		snapRows[r] = row
	}
	return &core.ResultSnapshot{RunID: core.NewRunID(), Columns: columns, Rows: snapRows}
}

func TestRegressionTransientMemoryNotRetained(t *testing.T) {
	snap := buildWide(10_000, 20)
	payload := float64(len(snap.Rows)) * 20 * 16 // 粗略估计
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	// 多轮宽表操作。
	for i := 0; i < 5; i++ {
		v := New(snap)
		_ = v.Sort([]SortKey{{Column: 0}})
		_ = v.Filter([]Filter{{Column: 3, Op: OpGt, Value: "100"}})
		_ = v.Page(0, 100)
	}
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	growth := float64(after.HeapAlloc) - float64(before.HeapAlloc)
	if growth > payload*6 {
		t.Fatalf("宽表操作驻留内存过大: growth=%.1fMB (payload≈%.1fMB)", growth/1e6, payload/1e6)
	}
}
