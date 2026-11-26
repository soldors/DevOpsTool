package result

import (
	"reflect"
	"testing"
)

func v33Indices(rows []PageRow) []int {
	indices := make([]int, len(rows))
	for i := range rows {
		indices[i] = rows[i].Index
	}
	return indices
}

func TestV33C3466StableSort(t *testing.T) {
	snapshot := buildSnapshot([][]string{
		{"2", "a", "x"}, {"1", "b", "y"}, {"2", "c", "x"}, {"2", "d", "z"}, {"1", "e", "y"},
	}, col("n", "int4"), col("label", "text"), col("group", "text"))
	t.Run("C3466", func(t *testing.T) {
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
			t.Fatal(err)
		}
		if got, want := v33Indices(view.Rows()), []int{1, 4, 0, 2, 3}; !reflect.DeepEqual(got, want) {
			t.Fatalf("stable equal-value order = %v, want %v", got, want)
		}
	})
	t.Run("C3467", func(t *testing.T) {
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 0}, {Column: 2}, {Column: 1, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		if got, want := v33Indices(view.Rows()), []int{4, 1, 2, 0, 3}; !reflect.DeepEqual(got, want) {
			t.Fatalf("multi-column order = %v, want %v", got, want)
		}
	})
	t.Run("C3468", func(t *testing.T) {
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
			t.Fatal(err)
		}
		if err := view.Sort([]SortKey{{Column: 0, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		if got, want := v33Indices(view.Rows()), []int{0, 2, 3, 1, 4}; !reflect.DeepEqual(got, want) {
			t.Fatalf("ascending-to-descending stable order = %v, want %v", got, want)
		}
	})
	t.Run("C3469", func(t *testing.T) {
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 1, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: "2"}}); err != nil {
			t.Fatal(err)
		}
		if position, ok := view.RowIndexOf("r2"); !ok || position < 0 || position >= view.Total() {
			t.Fatalf("old row selection lost: position=%d ok=%v rows=%+v", position, ok, view.Rows())
		}
	})
	t.Run("C3470", func(t *testing.T) {
		oldView := New(snapshot)
		replacement := buildSnapshot([][]string{{"9", "new"}}, col("n", "int4"), col("label", "text"))
		newView := New(replacement)
		if oldView.Snapshot() != snapshot || newView.Snapshot() != replacement || oldView.Total() != 5 || newView.Total() != 1 {
			t.Fatalf("snapshot replacement crossed views: old=%+v new=%+v", oldView.Snapshot(), newView.Snapshot())
		}
		if _, ok := newView.RowIndexOf("r0"); !ok {
			t.Fatal("new snapshot row identity missing")
		}
		if _, ok := newView.RowIndexOf("r4"); ok {
			t.Fatal("old snapshot row identity leaked into replacement")
		}
	})
}
