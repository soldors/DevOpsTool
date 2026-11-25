package result

import (
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestV33C3451RawValues(t *testing.T) {
	t.Run("C3451", func(t *testing.T) {
		snapshot := c1ShortRowSnapshot()
		before := c1ShortRowSnapshot()
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 0}, {Column: 1}}); err != nil {
			t.Fatal(err)
		}
		if err := view.Filter([]Filter{{Column: 2, Op: OpIsNotNull}}); err != nil {
			t.Fatal(err)
		}
		_ = view.Page(1, 2)
		if !reflect.DeepEqual(snapshot, before) {
			t.Fatalf("short-row operations mutated source: got=%+v want=%+v", snapshot, before)
		}
	})
	t.Run("C3452", func(t *testing.T) {
		snapshot := &core.ResultSnapshot{
			Columns: []core.Column{{Name: "value", TypeName: "text"}},
			Rows: []core.Row{
				{{Value: "", Text: ""}},
				{{Value: nil, Text: ""}},
			},
		}
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
			t.Fatal(err)
		}
		rows := view.Rows()
		if len(rows) != 2 || rows[0].Index != 1 || rows[1].Index != 0 || snapshot.Rows[0][0].Value == nil || snapshot.Rows[1][0].Value != nil {
			t.Fatalf("empty string and NULL collapsed: rows=%+v snapshot=%+v", rows, snapshot.Rows)
		}
	})
	t.Run("C3453", func(t *testing.T) {
		snapshot := &core.ResultSnapshot{
			Columns: []core.Column{{Name: "value", TypeName: "text"}},
			Rows:    []core.Row{{{Value: nil, Text: "NULL"}}, {{Value: "x", Text: "x"}}},
		}
		view := New(snapshot)
		if err := view.Filter([]Filter{{Column: 0, Op: OpIsNull}}); err != nil {
			t.Fatal(err)
		}
		rows := view.Rows()
		if len(rows) != 1 || rows[0].Cells[0].Text != "NULL" || snapshot.Rows[0][0].Text != "NULL" {
			t.Fatalf("explicit NULL source text changed: rows=%+v snapshot=%+v", rows, snapshot.Rows)
		}
	})
	t.Run("C3454", func(t *testing.T) {
		text := strings.Repeat("中", 50_000)
		snapshot := &core.ResultSnapshot{
			Columns: []core.Column{{Name: "value", TypeName: "text"}},
			Rows:    []core.Row{{{Value: text, Text: text}}, {{Value: "short", Text: "short"}}},
		}
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
			t.Fatal(err)
		}
		page := view.Page(1, 1)
		if len(page) != 1 || page[0].Index != 0 || page[0].Cells[0].Text != text || snapshot.Rows[0][0].Text != text {
			t.Fatalf("long string source changed: page=%+v", page)
		}
	})
	t.Run("C3455", func(t *testing.T) {
		snapshot := &core.ResultSnapshot{
			Columns: []core.Column{{Name: "dup", TypeName: "text"}, {Name: "dup", TypeName: "text"}},
			Rows:    []core.Row{{{Value: "b", Text: "b"}, {Value: "a", Text: "a"}}, {{Value: "a", Text: "a"}, {Value: "b", Text: "b"}}},
		}
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 1}}); err != nil {
			t.Fatal(err)
		}
		rows := view.Rows()
		if len(rows) != 2 || rows[0].Index != 0 || rows[1].Index != 1 || !reflect.DeepEqual(view.Columns(), snapshot.Columns) {
			t.Fatalf("duplicate column identity drifted: rows=%+v columns=%+v", rows, view.Columns())
		}
	})
}
