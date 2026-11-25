package result

import (
	"reflect"
	"testing"
)

func TestV33C3471FilterAndPage(t *testing.T) {
	snapshot := buildSnapshot([][]string{
		{"1", "a"}, {"2", "b"}, {"3", "c"}, {"4", "d"}, {"5", "e"},
	}, col("n", "int4"), col("label", "text"))
	t.Run("C3471", func(t *testing.T) {
		view := New(snapshot)
		if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: "99"}}); err != nil {
			t.Fatal(err)
		}
		if view.Total() != 0 || len(view.Rows()) != 0 || len(view.Page(0, 10)) != 0 {
			t.Fatalf("empty filtered view = %+v", view.Rows())
		}
		view.Reset()
		if view.Total() != 5 {
			t.Fatalf("reset after empty filter = %d", view.Total())
		}
	})
	t.Run("C3472", func(t *testing.T) {
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 0, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		if err := view.Filter([]Filter{{Column: 0, Op: OpGe, Value: "2"}}); err != nil {
			t.Fatal(err)
		}
		page := view.Page(2, 2)
		if len(page) != 2 {
			t.Fatalf("expected full last page, got %+v", page)
		}
		if err := view.Filter([]Filter{{Column: 0, Op: OpLe, Value: "4"}}); err != nil {
			t.Fatal(err)
		}
		page = view.Page(2, 2)
		if len(page) != 1 || page[0].Index != 1 {
			t.Fatalf("short filtered last page = %+v", page)
		}
	})
	t.Run("C3473", func(t *testing.T) {
		view := New(snapshot)
		if err := view.Filter([]Filter{{Column: 0, Op: OpGt, Value: "1"}, {Column: 0, Op: OpLt, Value: "5"}}); err != nil {
			t.Fatal(err)
		}
		if got, want := v33Indices(view.Rows()), []int{1, 2, 3}; !reflect.DeepEqual(got, want) {
			t.Fatalf("exclusive range = %v, want %v", got, want)
		}
		view.Reset()
		if err := view.Filter([]Filter{{Column: 0, Op: OpGe, Value: "2"}, {Column: 0, Op: OpLe, Value: "4"}}); err != nil {
			t.Fatal(err)
		}
		if got, want := v33Indices(view.Rows()), []int{1, 2, 3}; !reflect.DeepEqual(got, want) {
			t.Fatalf("inclusive range = %v, want %v", got, want)
		}
	})
	t.Run("C3474", func(t *testing.T) {
		view := New(snapshot)
		if err := view.Filter([]Filter{{Column: 0, Op: OpGe, Value: "3"}, {Column: 0, Op: OpLe, Value: "3"}}); err != nil {
			t.Fatal(err)
		}
		if got, want := v33Indices(view.Rows()), []int{2}; !reflect.DeepEqual(got, want) {
			t.Fatalf("two-character boundary operators = %v, want %v", got, want)
		}
	})
	t.Run("C3475", func(t *testing.T) {
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 0, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		if err := view.Filter([]Filter{{Column: 0, Op: OpLt, Value: "4"}}); err != nil {
			t.Fatal(err)
		}
		view.Reset()
		if got, want := v33Indices(view.Rows()), []int{0, 1, 2, 3, 4}; !reflect.DeepEqual(got, want) {
			t.Fatalf("reset did not restore original order: %v", got)
		}
	})
}
