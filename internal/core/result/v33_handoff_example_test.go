package result

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestV33C3496Handoff(t *testing.T) {
	t.Run("C3496", func(t *testing.T) {
		const want = "9007199254740993|9007199254740992|1\n" +
			"0.10000000000000001|0.1|1\n" +
			"1e9223372036854775808|2000e9223372036854775807|-1\n" +
			"-0|+0|0\n" +
			"2|NaN|-1\n" +
			"2024-01-01T08:00:00+08:00|2024-01-01T00:00:00Z|0\n"
		if got := v33PrecisionTable(); got != want {
			t.Fatalf("precision table = %q, want %q", got, want)
		}
	})
	t.Run("C3497", func(t *testing.T) {
		const want = "columns=dup:int4|dup:text|amount:numeric\n" +
			"r2|2|2|c|<missing>\n" +
			"r0|0|2|a|10\n"
		if got := v33IdentityTable(); got != want {
			t.Fatalf("identity table = %q, want %q", got, want)
		}
	})
	t.Run("C3498", func(t *testing.T) {
		const want = "columns=id:int8|label:text|amount:numeric\n" +
			"r1|1|<null>|null|<null>\n" +
			"r2|2|1|<empty>|<empty>\n" +
			"r4|4|2|a|<missing>\n" +
			"r0|0|2|=公式|0.10000000000000001\n" +
			"r3|3|2|a|10\n"
		if got := v33FrozenSampleTable(); got != want {
			t.Fatalf("frozen sample = %q, want %q", got, want)
		}
	})
	t.Run("C3499", func(t *testing.T) {
		metrics := v33ReadResourceMetrics(t)
		if len(metrics.Scenarios) != 5 {
			t.Fatalf("resource scenario count = %d", len(metrics.Scenarios))
		}
		sortMetrics := metrics.Scenarios["C3487"]
		if sortMetrics.CurrentNsPerOp >= sortMetrics.LegacyNsPerOp || sortMetrics.CurrentAllocsPerOp >= sortMetrics.LegacyAllocsPerOp {
			t.Fatalf("resource metrics do not show sort improvement: %+v", sortMetrics)
		}
		scriptPath := filepath.Join("..", "..", "..", filepath.FromSlash(metrics.Script))
		script, err := os.ReadFile(scriptPath)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(script), "TestV33C3486WidePerformance") || !strings.Contains(string(script), "CGO_ENABLED") {
			t.Fatalf("resource script is not reproducible: %s", scriptPath)
		}
	})
}

func ExampleCompareCells_precision() {
	fmt.Print(v33PrecisionTable())
	// Output:
	// 9007199254740993|9007199254740992|1
	// 0.10000000000000001|0.1|1
	// 1e9223372036854775808|2000e9223372036854775807|-1
	// -0|+0|0
	// 2|NaN|-1
	// 2024-01-01T08:00:00+08:00|2024-01-01T00:00:00Z|0
}

func ExampleView_rowColumnIdentity() {
	fmt.Print(v33IdentityTable())
	// Output:
	// columns=dup:int4|dup:text|amount:numeric
	// r2|2|2|c|<missing>
	// r0|0|2|a|10
}

func Example_frozenSample() {
	fmt.Print(v33FrozenSampleTable())
	// Output:
	// columns=id:int8|label:text|amount:numeric
	// r1|1|<null>|null|<null>
	// r2|2|1|<empty>|<empty>
	// r4|4|2|a|<missing>
	// r0|0|2|=公式|0.10000000000000001
	// r3|3|2|a|10
}

func Example_resourceMetrics() {
	metrics := v33ReadResourceMetrics(nil)
	sortMetrics := metrics.Scenarios["C3487"]
	fmt.Printf("sort ns/op %d -> %d; allocs/op %d -> %d\nscript %s\n",
		sortMetrics.LegacyNsPerOp, sortMetrics.CurrentNsPerOp,
		sortMetrics.LegacyAllocsPerOp, sortMetrics.CurrentAllocsPerOp, metrics.Script)
	// Output:
	// sort ns/op 30963811 -> 2277471; allocs/op 122998 -> 40
	// script reports/core/v33/C33-03/checks/C3499-resource-metrics.ps1
}

func v33PrecisionTable() string {
	pairs := []struct {
		left, right, typeName string
	}{
		{"9007199254740993", "9007199254740992", "int8"},
		{"0.10000000000000001", "0.1", "numeric"},
		{"1e9223372036854775808", "2000e9223372036854775807", "numeric"},
		{"-0", "+0", "numeric"},
		{"2", "NaN", "numeric"},
		{"2024-01-01T08:00:00+08:00", "2024-01-01T00:00:00Z", "timestamptz"},
	}
	var out strings.Builder
	for _, pair := range pairs {
		left := core.Cell{Value: pair.left, Text: pair.left}
		right := core.Cell{Value: pair.right, Text: pair.right}
		fmt.Fprintf(&out, "%s|%s|%d\n", pair.left, pair.right, CompareCells(left, right, pair.typeName))
	}
	return out.String()
}

func v33IdentityTable() string {
	snapshot := &core.ResultSnapshot{
		Columns: []core.Column{{Name: "dup", TypeName: "int4"}, {Name: "dup", TypeName: "text"}, {Name: "amount", TypeName: "numeric"}},
		Rows: []core.Row{
			{{Value: "2", Text: "2"}, {Value: "a", Text: "a"}, {Value: "10", Text: "10"}},
			{{Value: "1", Text: "1"}, {Value: "b", Text: "b"}, {Value: "2", Text: "2"}},
			{{Value: "2", Text: "2"}, {Value: "c", Text: "c"}},
			{{Value: "2", Text: "2"}, {Value: "a", Text: "a"}, {Value: "10", Text: "10"}},
		},
	}
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}, {Column: 2}}); err != nil {
		panic(err)
	}
	var out strings.Builder
	out.WriteString("columns=dup:int4|dup:text|amount:numeric\n")
	for _, row := range view.Page(1, 2) {
		fmt.Fprintf(&out, "%s|%d|%s|%s|%s\n", row.RowID, row.Index,
			v33HandoffCell(row.Cells, 0), v33HandoffCell(row.Cells, 1), v33HandoffCell(row.Cells, 2))
	}
	return out.String()
}

func v33FrozenSampleTable() string {
	data, err := os.ReadFile(filepath.Join("testdata", "v33", "frozen_sample.json"))
	if err != nil {
		panic(err)
	}
	var snapshot core.ResultSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		panic(err)
	}
	view := New(&snapshot)
	if err := view.Sort([]SortKey{{Column: 0}, {Column: 2}}); err != nil {
		panic(err)
	}
	var out strings.Builder
	fmt.Fprintf(&out, "columns=%s:%s|%s:%s|%s:%s\n",
		snapshot.Columns[0].Name, snapshot.Columns[0].TypeName,
		snapshot.Columns[1].Name, snapshot.Columns[1].TypeName,
		snapshot.Columns[2].Name, snapshot.Columns[2].TypeName)
	for _, row := range view.Rows() {
		fmt.Fprintf(&out, "%s|%d|%s|%s|%s\n", row.RowID, row.Index,
			v33HandoffCell(row.Cells, 0), v33HandoffCell(row.Cells, 1), v33HandoffCell(row.Cells, 2))
	}
	return out.String()
}

func v33HandoffCell(row core.Row, column int) string {
	if column >= len(row) {
		return "<missing>"
	}
	cell := row[column]
	if cell.Value == nil {
		return "<null>"
	}
	if cell.Text == "" {
		return "<empty>"
	}
	return cell.Text
}

type v33ResourceMetrics struct {
	Sample struct {
		Rows    int `json:"rows"`
		Columns int `json:"columns"`
	} `json:"sample"`
	Script    string                       `json:"script"`
	Scenarios map[string]v33ScenarioMetric `json:"scenarios"`
}

type v33ScenarioMetric struct {
	LegacyNsPerOp      int64 `json:"legacyNsPerOp"`
	LegacyBytesPerOp   int64 `json:"legacyBytesPerOp"`
	LegacyAllocsPerOp  int64 `json:"legacyAllocsPerOp"`
	CurrentNsPerOp     int64 `json:"currentNsPerOp"`
	CurrentBytesPerOp  int64 `json:"currentBytesPerOp"`
	CurrentAllocsPerOp int64 `json:"currentAllocsPerOp"`
}

func v33ReadResourceMetrics(t *testing.T) v33ResourceMetrics {
	data, err := os.ReadFile(filepath.Join("testdata", "v33", "resource_metrics.json"))
	if err != nil {
		if t == nil {
			panic(err)
		}
		t.Fatal(err)
	}
	var metrics v33ResourceMetrics
	if err := json.Unmarshal(data, &metrics); err != nil {
		if t == nil {
			panic(err)
		}
		t.Fatal(err)
	}
	return metrics
}
