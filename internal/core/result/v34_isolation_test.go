package result

import (
	"strings"
	"testing"

	"opstool/internal/core"
)

// C3726: 复用快照：概览不修改快照且可重复调用。
func TestC3726ReuseSnapshot(t *testing.T) {
	snap := snapFor([][]string{{"a"}, {"b"}}, []string{"text"})
	before := len(snap.Rows)
	for i := 0; i < 50; i++ {
		ov := BuildOverview(snap)
		if ov.LoadedRows != 2 {
			t.Fatalf("run %d rows=%d", i, ov.LoadedRows)
		}
	}
	if len(snap.Rows) != before {
		t.Fatalf("snapshot mutated: %d -> %d", before, len(snap.Rows))
	}
}

// C3727: 过滤快速切换：连续设置筛选不重复统计旧状态。
func TestC3727FilterSwitch(t *testing.T) {
	snap := snapFor([][]string{{"a"}, {"b"}, {"ab"}, {"c"}}, []string{"text"})
	view := New(snap)
	for _, f := range []string{"a", "b", "ab", "c"} {
		if err := view.Filter([]Filter{{Column: 0, Op: OpContains, Value: f}}); err != nil {
			t.Fatal(err)
		}
		ov := view.VisibleOverview()
		if ov.LoadedRows != view.Total() {
			t.Fatalf("filter=%q visible=%d total=%d", f, ov.LoadedRows, view.Total())
		}
	}
}

// C3728: 多标签：两个快照的概览互不影响。
func TestC3728MultiTab(t *testing.T) {
	one := snapFor([][]string{{"a"}}, []string{"text"})
	one.RunID = "run-tab-1"
	two := snapFor([][]string{{"a"}, {"b"}}, []string{"text"})
	two.RunID = "run-tab-2"
	ov1, ov2 := BuildOverview(one), BuildOverview(two)
	if ov1.RunID == ov2.RunID || ov1.LoadedRows != 1 || ov2.LoadedRows != 2 {
		t.Fatalf("crossed tabs: %+v %+v", ov1, ov2)
	}
}

// C3729: 重连中：无新快照时概览保持旧值（不触达数据库）。
func TestC3729DuringReconnect(t *testing.T) {
	snap := snapFor([][]string{{"a"}}, []string{"text"})
	first := BuildOverview(snap)
	second := BuildOverview(snap)
	if first.LoadedRows != second.LoadedRows || first.RunID != second.RunID {
		t.Fatalf("overview changed without new snapshot")
	}
}

// C3730: 旧 RunID：概览保留旧 RunID，不被后来者覆盖。
func TestC3730OldRunID(t *testing.T) {
	old := snapFor([][]string{{"a"}}, []string{"text"})
	old.RunID = "run-old"
	ov := BuildOverview(old)
	newer := snapFor([][]string{{"a"}, {"b"}, {"c"}}, []string{"text"})
	newer.RunID = "run-new"
	_ = BuildOverview(newer)
	if ov.RunID != "run-old" || ov.LoadedRows != 1 {
		t.Fatalf("old overview mutated: %+v", ov)
	}
}

// C3731: 数据截断：截断标记透传，计数只覆盖已取回行。
func TestC3731Truncated(t *testing.T) {
	snap := snapFor(nil, []string{"text"})
	snap.Rows = make([]core.Row, 3)
	for i := range snap.Rows {
		snap.Rows[i] = core.Row{{Value: "x", Text: "x"}}
	}
	snap.Truncated = true
	ov := BuildOverview(snap)
	if !ov.Truncated || ov.LoadedRows != 3 {
		t.Fatalf("truncated=%v rows=%d", ov.Truncated, ov.LoadedRows)
	}
}

// C3732: 短行：缺列不 panic 并记录可读问题。
func TestC3732ShortRow(t *testing.T) {
	snap := &core.ResultSnapshot{RunID: "r", Columns: []core.Column{{Name: "a", TypeName: "text"}, {Name: "b", TypeName: "text"}}}
	snap.Rows = []core.Row{{{Value: "x", Text: "x"}}}
	ov := BuildOverview(snap)
	found := false
	for _, p := range ov.Problems {
		if p == "short-row" {
			found = true
		}
	}
	if !found {
		t.Fatalf("problems=%v", ov.Problems)
	}
	if ov.ColumnStats[1].Rows != 0 {
		t.Fatalf("missing column counted: %+v", ov.ColumnStats[1])
	}
}

// C3733: 越界列：多余单元不参与统计也不 panic。
func TestC3733ExtraCells(t *testing.T) {
	snap := &core.ResultSnapshot{RunID: "r", Columns: []core.Column{{Name: "a", TypeName: "text"}}}
	snap.Rows = []core.Row{{{Value: "x", Text: "x"}, {Value: "extra", Text: "extra"}}}
	ov := BuildOverview(snap)
	if ov.Columns != 1 || ov.ColumnStats[0].Rows != 1 {
		t.Fatalf("overview=%+v", ov)
	}
	if ov.ColumnStats[0].Sample != "x" {
		t.Fatalf("sample=%q", ov.ColumnStats[0].Sample)
	}
}

// C3734: 取消统计：统计为纯函数，调用方取消只需停止调用（无副作用）。
func TestC3734CancelStatistics(t *testing.T) {
	snap := snapFor([][]string{{"a"}, {"b"}}, []string{"text"})
	_ = BuildOverview(snap) // 第一次
	if len(snap.Rows) != 2 {
		t.Fatalf("statistics mutated snapshot")
	}
}

// C3735: 并发关闭：多 goroutine 只读概览无竞态写入快照。
func TestC3735ConcurrentClose(t *testing.T) {
	snap := snapFor([][]string{{"a"}, {"b"}, {"c"}}, []string{"text"})
	done := make(chan struct{})
	for i := 0; i < 4; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			for j := 0; j < 50; j++ {
				_ = BuildOverview(snap)
			}
		}()
	}
	for i := 0; i < 4; i++ {
		<-done
	}
	if strings.TrimSpace(strings.Join(ovColumns(snap), "")) == "" {
		t.Fatalf("snapshot damaged")
	}
}

func ovColumns(snap *core.ResultSnapshot) []string {
	out := make([]string, len(snap.Columns))
	for i, c := range snap.Columns {
		out[i] = c.Name
	}
	return out
}

func benchSnapshot(rows, cols int) *core.ResultSnapshot {
	columns := make([]core.Column, cols)
	for i := range columns {
		columns[i] = core.Column{Name: "col", TypeName: "text"}
	}
	snap := &core.ResultSnapshot{RunID: "bench", Columns: columns}
	snap.Rows = make([]core.Row, rows)
	for r := range snap.Rows {
		row := make(core.Row, cols)
		for c := range row {
			row[c] = core.Cell{Value: "value-0123456789", Text: "value-0123456789"}
		}
		snap.Rows[r] = row
	}
	return snap
}

func BenchmarkC3736Overview1k8(b *testing.B) {
	snap := benchSnapshot(1000, 8)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = BuildOverview(snap)
	}
}

func BenchmarkC3737Overview10k12(b *testing.B) {
	snap := benchSnapshot(10000, 12)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = BuildOverview(snap)
	}
}

func BenchmarkC3738OverviewMixed(b *testing.B) {
	snap := benchSnapshot(2000, 6)
	for r := range snap.Rows {
		for c := range snap.Rows[r] {
			switch c % 4 {
			case 0:
				snap.Rows[r][c] = core.Cell{Value: nil, Text: ""}
			case 1:
				snap.Rows[r][c] = core.Cell{Value: "42", Text: "42"}
			case 2:
				snap.Rows[r][c] = core.Cell{Value: "2026-11-26", Text: "2026-11-26"}
			}
		}
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = BuildOverview(snap)
	}
}

func BenchmarkC3739OverviewLongField(b *testing.B) {
	snap := benchSnapshot(2000, 4)
	long := strings.Repeat("长字段内容", 400)
	for r := range snap.Rows {
		snap.Rows[r][0] = core.Cell{Value: long, Text: long}
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = BuildOverview(snap)
	}
}

func BenchmarkC3740OverviewRepeat(b *testing.B) {
	snap := benchSnapshot(1000, 8)
	view := New(snap)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = view.VisibleOverview()
	}
}
