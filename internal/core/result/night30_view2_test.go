package result

import (
	"reflect"
	"strconv"
	"testing"
)

func TestNight30C21MultiKeyStableIdentity(t *testing.T) {
	snapshot := buildSnapshot([][]string{
		{"2", "10", "a"}, {"2", "5", "b"}, {"2", "5", "c"}, {"2", "d"}, {"␀", "␀", "null"},
	}, col("n", "int4"), col("n", "numeric"), col("label", "text"))
	snapshot.Rows[3] = snapshot.Rows[3][:1]
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}, {Column: 1, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	rows := view.Rows()
	labels := make([]string, len(rows))
	for i, row := range rows {
		labels[i] = cellAt(row.Cells, 2).Text
	}
	if got, want := labels, []string{"null", "a", "b", "c", ""}; !reflect.DeepEqual(got, want) {
		t.Fatalf("multi-key labels = %v, want %v", got, want)
	}
	wantIndices := []int{4, 0, 1, 2, 3}
	for i, row := range rows {
		if row.Index != wantIndices[i] || row.RowID != RowID(wantIndices[i]) {
			t.Fatalf("row identity changed: %+v", row)
		}
	}
	if snapshot.Rows[3][0].Text != "2" || len(snapshot.Rows[3]) != 1 {
		t.Fatal("sort mutated short snapshot row")
	}
}

func TestNight30C22PaginationRecalculation(t *testing.T) {
	data := make([][]string, 25)
	for i := range data {
		data[i] = []string{night30IntString(i)}
	}
	view := New(buildSnapshot(data, col("n", "int4")))
	if got := view.Page(20, 10); len(got) != 5 || got[0].Index != 20 || got[4].Index != 24 {
		t.Fatalf("tail page = %+v", got)
	}
	if err := view.Filter([]Filter{{Column: 0, Op: OpGe, Value: "20"}}); err != nil {
		t.Fatal(err)
	}
	if view.Total() != 5 || len(view.Page(0, 2)) != 2 || len(view.Page(4, 2)) != 1 || len(view.Page(5, 2)) != 0 {
		t.Fatal("filtered pagination did not recalculate")
	}
	view.Reset()
	if view.Total() != 25 || len(view.Page(24, 10)) != 1 {
		t.Fatal("reset pagination incorrect")
	}
	if err := view.Filter([]Filter{{Column: 0, Op: OpGt, Value: "100"}}); err != nil {
		t.Fatal(err)
	}
	if view.Total() != 0 || len(view.Page(0, 10)) != 0 {
		t.Fatal("empty view pagination incorrect")
	}
}

func TestNight30C49NegativeZero(t *testing.T) {
	values := []string{"-0", "0.00", "-0e100", "-1e-1000", "1e-1000", "-000.5", ".5"}
	rows := make([][]string, len(values))
	for i, value := range values {
		rows[i] = []string{value, night30IntString(i)}
	}
	view := New(buildSnapshot(rows, col("n", "numeric"), col("id", "text")))
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if got, want := night30Labels(view.Rows()), []string{"5", "3", "0", "1", "2", "4", "6"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("negative zero order = %v, want %v", got, want)
	}
	for _, zero := range []string{"-0", "0.00", "-0e100"} {
		if !MatchCell(night30Cell(zero), "numeric", Filter{Op: OpEq, Value: "0"}) {
			t.Fatalf("zero equality failed: %s", zero)
		}
	}
	if !MatchCell(night30Cell("-1e-1000"), "numeric", Filter{Op: OpLt, Value: "0"}) {
		t.Fatal("tiny negative number is not below zero")
	}
}

func night30IntString(value int) string { return strconv.Itoa(value) }
