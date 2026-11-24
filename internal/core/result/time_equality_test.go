package result

import (
	"reflect"
	"testing"

	"opstool/internal/core"
)

func TestDay27C4TimeEqualityUsesInstant(t *testing.T) {
	snapshot := c4TimeSnapshot()
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c4Labels(view.Rows()), []string{"<NULL>", "offset", "utc", "east", "west", "frac1", "frac2", "NOT-A-TIME", "not-a-time"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("time sort = %v, want %v", got, want)
	}
	if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: "2023-12-31T23:30:00Z"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c4Labels(view.Rows()), []string{"offset", "utc", "east", "west"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("instant equality = %v, want %v", got, want)
	}
	if err := view.Filter([]Filter{{Column: 1, Op: OpEq, Value: "utc"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c4Labels(view.Rows()), []string{"utc"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("continuous filter order = %v, want %v", got, want)
	}
}

func TestDay27C4TimeNotEqualAndFractionalPrecision(t *testing.T) {
	view := New(c4TimeSnapshot())
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]Filter{{Column: 0, Op: OpNe, Value: "2023-12-31T23:30:00Z"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c4Labels(view.Rows()), []string{"frac1", "frac2", "NOT-A-TIME", "not-a-time"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("instant inequality = %v, want %v", got, want)
	}

	view.Reset()
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: "2024-01-01 00:00:00.100"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c4Labels(view.Rows()), []string{"frac1", "frac2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("fractional equality = %v, want %v", got, want)
	}
}

func TestDay27C4InvalidTimeTextKeepsCaseFoldedEquality(t *testing.T) {
	view := New(c4TimeSnapshot())
	if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: "not-a-time"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c4Labels(view.Rows()), []string{"not-a-time", "NOT-A-TIME"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("invalid text equality = %v, want %v", got, want)
	}
	view.Reset()
	if err := view.Filter([]Filter{{Column: 0, Op: OpNe, Value: "not-a-time"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c4Labels(view.Rows()), []string{"offset", "utc", "east", "west", "frac1", "frac2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("invalid text inequality = %v, want %v", got, want)
	}
}

func TestDay27C4TimeNullAndRangeSemantics(t *testing.T) {
	view := New(c4TimeSnapshot())
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]Filter{{Column: 0, Op: OpGt, Value: "2023-12-31T23:30:00Z"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c4Labels(view.Rows()), []string{"frac1", "frac2", "NOT-A-TIME", "not-a-time"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("time range = %v, want %v", got, want)
	}
	view.Reset()
	if err := view.Filter([]Filter{{Column: 0, Op: OpIsNull}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c4Labels(view.Rows()), []string{"<NULL>"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("time null = %v, want %v", got, want)
	}
}

func c4TimeSnapshot() *core.ResultSnapshot {
	values := []struct{ text, label string }{
		{"2024-01-01T00:30:00+01:00", "offset"},
		{"2023-12-31T23:30:00Z", "utc"},
		{"2024-01-01T07:30:00+08:00", "east"},
		{"2023-12-31T18:30:00-05:00", "west"},
		{"2024-01-01 00:00:00.1", "frac1"},
		{"2024-01-01 00:00:00.100000000", "frac2"},
		{"not-a-time", "not-a-time"},
		{"NOT-A-TIME", "NOT-A-TIME"},
		{"", "<NULL>"},
	}
	rows := make([]core.Row, len(values))
	for i, value := range values {
		if value.label == "<NULL>" {
			rows[i] = core.Row{{}, {Value: value.label, Text: value.label}}
			continue
		}
		rows[i] = core.Row{
			{Value: value.text, Text: value.text},
			{Value: value.label, Text: value.label},
		}
	}
	return &core.ResultSnapshot{
		Columns: []core.Column{{Name: "time", TypeName: "timestamptz"}, {Name: "label", TypeName: "text"}},
		Rows:    rows,
	}
}

func c4Labels(rows []PageRow) []string {
	labels := make([]string, len(rows))
	for i, row := range rows {
		labels[i] = row.Cells[1].Text
	}
	return labels
}
