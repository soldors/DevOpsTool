package result_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/export"
	result "opstool/internal/core/result"
)

func TestC1ShortRowsSortFilterPageAndExport(t *testing.T) {
	snapshot := c1ShortRowSnapshot()
	before := c1ShortRowSnapshot()
	view := result.New(snapshot)
	if err := view.Sort([]result.SortKey{{Column: 0}, {Column: 1}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c1RowIndices(view.Rows()), []int{0, 5, 2, 1, 4, 3}; !reflect.DeepEqual(got, want) {
		t.Fatalf("short-row sort = %v, want %v", got, want)
	}
	page := view.Page(1, 3)
	if got, want := c1RowIndices(page), []int{5, 2, 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("page indices = %v, want %v", got, want)
	}
	for i, row := range page {
		if row.RowID != result.RowID(row.Index) || row.Index != []int{5, 2, 1}[i] {
			t.Fatalf("row identity changed: %+v", row)
		}
	}

	path := filepath.Join(t.TempDir(), "short-rows.csv")
	order := make([]int, len(view.Rows()))
	for i, row := range view.Rows() {
		order[i] = row.Index
	}
	svc := export.NewService(core.NewDispatcher())
	if _, err := svc.StartSync(context.Background(), export.Request{
		TargetPath: path, Snapshot: snapshot, Order: order, IncludeHeader: true,
	}); err != nil {
		t.Fatal(err)
	}
	svc.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"id", "label", "amount"},
		{"", "", ""},
		{"", "z", "1"},
		{"1", "", ""},
		{"2", "", ""},
		{"2", "a", "2"},
		{"2", "b", "10"},
	}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("export = %q, want %q", records, want)
	}
	if !reflect.DeepEqual(snapshot, before) {
		t.Fatal("short-row view mutated the snapshot")
	}
}

func TestC1MissingCellsBehaveAsNull(t *testing.T) {
	snapshot := c1ShortRowSnapshot()
	view := result.New(snapshot)
	if err := view.Filter([]result.Filter{{Column: 2, Op: result.OpIsNull}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c1RowIndices(view.Rows()), []int{0, 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("missing amount IsNull = %v, want %v", got, want)
	}

	view.Reset()
	if err := view.Filter([]result.Filter{{Column: 1, Op: result.OpIsNull}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c1RowIndices(view.Rows()), []int{0, 1, 2}; !reflect.DeepEqual(got, want) {
		t.Fatalf("missing label IsNull = %v, want %v", got, want)
	}

	textSnapshot := &core.ResultSnapshot{
		Columns: []core.Column{{Name: "text", TypeName: "text"}},
		Rows: []core.Row{
			{}, {{Value: nil, Text: ""}}, {{Value: "", Text: ""}}, {{Value: "x", Text: "x"}},
		},
	}
	textView := result.New(textSnapshot)
	if err := textView.Sort([]result.SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c1RowIndices(textView.Rows()), []int{0, 1, 2, 3}; !reflect.DeepEqual(got, want) {
		t.Fatalf("NULL/missing/empty sort = %v, want %v", got, want)
	}
	if err := textView.Filter([]result.Filter{{Column: 0, Op: result.OpEq, Value: ""}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c1RowIndices(textView.Rows()), []int{2}; !reflect.DeepEqual(got, want) {
		t.Fatalf("empty-string equality = %v, want %v", got, want)
	}
}

func TestC1AmountSortTreatsMissingAsNull(t *testing.T) {
	view := result.New(c1ShortRowSnapshot())
	if err := view.Sort([]result.SortKey{{Column: 2}}); err != nil {
		t.Fatal(err)
	}
	if got, want := c1RowIndices(view.Rows()), []int{0, 1, 5, 4, 3, 2}; !reflect.DeepEqual(got, want) {
		t.Fatalf("amount sort = %v, want %v", got, want)
	}
}

func c1ShortRowSnapshot() *core.ResultSnapshot {
	return &core.ResultSnapshot{
		Columns: []core.Column{
			{Name: "id", TypeName: "int8"},
			{Name: "label", TypeName: "text"},
			{Name: "amount", TypeName: "numeric"},
		},
		Rows: []core.Row{
			{},
			{{Value: "2", Text: "2"}},
			{{Value: "1", Text: "1"}, {Value: nil, Text: ""}, {Value: "", Text: ""}},
			{{Value: "2", Text: "2"}, {Value: "b", Text: "b"}, {Value: "10", Text: "10"}},
			{{Value: "2", Text: "2"}, {Value: "a", Text: "a"}, {Value: "2", Text: "2"}},
			{{Value: nil, Text: ""}, {Value: "z", Text: "z"}, {Value: "1", Text: "1"}},
		},
	}
}

func c1RowIndices(rows []result.PageRow) []int {
	indices := make([]int, len(rows))
	for i, row := range rows {
		indices[i] = row.Index
	}
	return indices
}
