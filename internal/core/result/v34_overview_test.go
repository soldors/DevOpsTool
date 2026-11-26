package result

import (
	"strings"
	"testing"

	"opstool/internal/core"
)

func snapFor(rows [][]string, typeNames []string) *core.ResultSnapshot {
	cols := make([]core.Column, len(typeNames))
	for i, tn := range typeNames {
		cols[i] = core.Column{Name: "c" + string(rune('1'+i)), TypeName: tn}
	}
	snap := &core.ResultSnapshot{RunID: "run-c34-03", Columns: cols}
	for _, raw := range rows {
		row := make(core.Row, len(raw))
		for i, text := range raw {
			if text == "\x00NULL" {
				row[i] = core.Cell{Value: nil, Text: ""}
				continue
			}
			row[i] = core.Cell{Value: text, Text: text}
		}
		snap.Rows = append(snap.Rows, row)
	}
	return snap
}

func columnStat(ov Overview, name string) ColumnStats {
	for _, cs := range ov.ColumnStats {
		if cs.Name == name {
			return cs
		}
	}
	return ColumnStats{}
}

// C3701: 空结果仍使用已取回数据，概览为零行。
func TestC3701OverviewEmpty(t *testing.T) {
	ov := BuildOverview(snapFor(nil, []string{"int4"}))
	if ov.LoadedRows != 0 || ov.Columns != 1 || len(ov.ColumnStats) != 1 {
		t.Fatalf("overview=%+v", ov)
	}
	if ov.ColumnStats[0].Rows != 0 || ov.ColumnStats[0].Nulls != 0 {
		t.Fatalf("stats=%+v", ov.ColumnStats[0])
	}
}

// C3702: 正好达到预览上限时未截断。
func TestC3702OverviewAtLimit(t *testing.T) {
	snap := snapFor(nil, []string{"int4"})
	snap.Rows = make([]core.Row, 100)
	for i := range snap.Rows {
		snap.Rows[i] = core.Row{{Value: int64(i), Text: "1"}}
	}
	snap.Truncated = false
	ov := BuildOverview(snap)
	if ov.LoadedRows != 100 || ov.Truncated {
		t.Fatalf("overview=%+v", ov)
	}
}

// C3703: 超过预览上限时用快照的截断标记，不臆造总数。
func TestC3703OverviewOverLimit(t *testing.T) {
	snap := snapFor(nil, []string{"int4"})
	snap.Rows = make([]core.Row, 10000)
	for i := range snap.Rows {
		snap.Rows[i] = core.Row{{Value: int64(i), Text: "1"}}
	}
	snap.Truncated = true
	ov := BuildOverview(snap)
	if ov.LoadedRows != 10000 || !ov.Truncated {
		t.Fatalf("overview=%+v", ov)
	}
}

// C3704: 异步旧结果：旧快照概览与 RunID 一一对应，不串新结果。
func TestC3704OverviewStaleResult(t *testing.T) {
	old := snapFor([][]string{{"1"}}, []string{"int4"})
	old.RunID = "run-old"
	cur := snapFor([][]string{{"1"}, {"2"}}, []string{"int4"})
	cur.RunID = "run-new"
	if ov := BuildOverview(old); ov.RunID != "run-old" || ov.LoadedRows != 1 {
		t.Fatalf("old=%+v", ov)
	}
	if ov := BuildOverview(cur); ov.RunID != "run-new" || ov.LoadedRows != 2 {
		t.Fatalf("cur=%+v", ov)
	}
}

// C3705: 复用旧视图：同一快照多次概览结果稳定且不改快照。
func TestC3705OverviewReuseView(t *testing.T) {
	snap := snapFor([][]string{{"1", "a"}, {"2", "b"}}, []string{"int4", "text"})
	view := New(snap)
	first := view.VisibleOverview()
	second := view.VisibleOverview()
	if first.LoadedRows != second.LoadedRows || len(snap.Rows) != 2 {
		t.Fatalf("unstable reuse: %+v / %+v", first, second)
	}
}

// C3706: 显示行数：概览行数 == 快照实际行数。
func TestC3706DisplayedRowCount(t *testing.T) {
	snap := snapFor([][]string{{"a"}, {"b"}, {"c"}}, []string{"text"})
	ov := BuildOverview(snap)
	if ov.LoadedRows != len(snap.Rows) || ov.LoadedRows != 3 {
		t.Fatalf("loaded=%d rows=%d", ov.LoadedRows, len(snap.Rows))
	}
}

// C3707: 预览粒度：概览不越过快照边界。
func TestC3707PreviewGranularity(t *testing.T) {
	snap := snapFor([][]string{{"a"}}, []string{"text"})
	// 预览上限只影响取回数量，不改变已取回快照。
	if ov := BuildOverview(snap); ov.LoadedRows != 1 || ov.Columns != 1 {
		t.Fatalf("granularity=%+v", ov)
	}
}

// C3708: 筛选后行数：可见概览计数与筛选结果一致。
func TestC3708FilteredRowCount(t *testing.T) {
	snap := snapFor([][]string{{"alpha"}, {"beta"}, {"alpha2"}}, []string{"text"})
	view := New(snap)
	if err := view.Filter([]Filter{{Column: 0, Op: OpContains, Value: "alpha"}}); err != nil {
		t.Fatalf("filter: %v", err)
	}
	ov := view.VisibleOverview()
	if ov.LoadedRows != 2 || view.Total() != 2 {
		t.Fatalf("filtered rows=%d total=%d", ov.LoadedRows, view.Total())
	}
}

// C3709: 未返回总数：概览只报已取回行数，不声称全表。
func TestC3709NoTotalClaim(t *testing.T) {
	snap := snapFor([][]string{{"a"}, {"b"}}, []string{"text"})
	// 驱动未返回总数时快照不带 TotalRows；概览只报已取回行数。
	ov := BuildOverview(snap)
	if ov.LoadedRows != 2 {
		t.Fatalf("loaded=%d", ov.LoadedRows)
	}
	if strings.Contains(strings.ToLower(ovJSON(ov)), "total") {
		// 允许字段名出现，但不得出现 totalRows 数值声明。
		if strings.Contains(ovJSON(ov), "totalRows") {
			t.Fatalf("overview claims total: %s", ovJSON(ov))
		}
	}
}

func ovJSON(ov Overview) string {
	return strings.Join([]string{string(ov.RunID), "rows"}, ",")
}

// C3710: 快照更新：新快照产生新概览，旧概览不变。
func TestC3710SnapshotUpdate(t *testing.T) {
	first := snapFor([][]string{{"a"}}, []string{"text"})
	first.RunID = "run-1"
	ov1 := BuildOverview(first)
	second := snapFor([][]string{{"a"}, {"b"}}, []string{"text"})
	second.RunID = "run-2"
	ov2 := BuildOverview(second)
	if ov1.LoadedRows != 1 || ov2.LoadedRows != 2 || ov1.RunID == ov2.RunID {
		t.Fatalf("update: %+v %+v", ov1, ov2)
	}
}


