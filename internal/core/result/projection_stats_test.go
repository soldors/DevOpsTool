package result

import (
	"fmt"
	"testing"

	"opstool/internal/core"
)

func TestBuildOverviewProjectionUsesOrderAndColumns(t *testing.T) {
	snapshot := &core.ResultSnapshot{RunID: "run", Truncated: true,
		Columns: []core.Column{{Name: "a", TypeName: "text"}, {Name: "b", TypeName: "text"}},
		Rows:    []core.Row{{{Value: "a0", Text: "a0"}, {Value: "b0", Text: "b0"}}, {{Value: "a1", Text: "a1"}, {Value: "b1", Text: "b1"}}, {{Value: "a2", Text: "a2"}, {Value: "b2", Text: "b2"}}},
	}
	overview := BuildOverviewProjection(snapshot, []int{2, 0}, []int{1})
	if overview.LoadedRows != 2 || overview.Columns != 1 || !overview.Truncated || len(overview.ColumnStats) != 1 {
		t.Fatalf("projection overview=%+v", overview)
	}
	stats := overview.ColumnStats[0]
	if stats.Name != "b" || stats.Rows != 2 || stats.Sample != "b2" {
		t.Fatalf("projected stats=%+v", stats)
	}
	emptyRows := BuildOverviewProjection(snapshot, []int{}, nil)
	if emptyRows.LoadedRows != 0 || emptyRows.Columns != 2 || emptyRows.ColumnStats[0].Rows != 0 {
		t.Fatalf("empty row projection=%+v", emptyRows)
	}
	emptyColumns := BuildOverviewProjection(snapshot, nil, []int{})
	if emptyColumns.LoadedRows != 3 || emptyColumns.Columns != 0 || len(emptyColumns.ColumnStats) != 0 {
		t.Fatalf("empty column projection=%+v", emptyColumns)
	}
}

func TestBuildOverviewProjectionKeepsSamplingContract(t *testing.T) {
	snapshot := &core.ResultSnapshot{Columns: []core.Column{{Name: "v", TypeName: "text"}}, Rows: make([]core.Row, overviewSampleLimit+5)}
	for i := range snapshot.Rows {
		snapshot.Rows[i] = core.Row{{Value: fmt.Sprintf("v%d", i), Text: fmt.Sprintf("v%d", i)}}
	}
	overview := BuildOverviewProjection(snapshot, nil, nil)
	if !overview.Sampled || overview.SampleLimit != overviewSampleLimit || overview.ColumnStats[0].Rows != overviewSampleLimit || overview.LoadedRows != len(snapshot.Rows) {
		t.Fatalf("sampling contract=%+v", overview)
	}
}

func TestVisibleOverviewUsesVisibleOrderWithoutChangingSampling(t *testing.T) {
	snapshot := &core.ResultSnapshot{Columns: []core.Column{{Name: "v", TypeName: "text"}}, Rows: make([]core.Row, overviewSampleLimit+5)}
	for i := range snapshot.Rows {
		snapshot.Rows[i] = core.Row{{Value: fmt.Sprintf("v%d", i), Text: fmt.Sprintf("v%d", i)}}
	}
	view := New(snapshot)
	if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: fmt.Sprintf("v%d", len(snapshot.Rows)-1)}}); err != nil {
		t.Fatal(err)
	}
	overview := view.VisibleOverview()
	if overview.LoadedRows != 1 || overview.Sampled || overview.SampleLimit != 0 || overview.ColumnStats[0].Sample != fmt.Sprintf("v%d", len(snapshot.Rows)-1) {
		t.Fatalf("visible overview=%+v", overview)
	}
}
