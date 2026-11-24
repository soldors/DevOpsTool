package result

import (
	"fmt"
	"testing"
)

func TestC2PageOffsetLimitOverflow(t *testing.T) {
	snap := buildSnapshot([][]string{{"a"}, {"b"}, {"c"}}, col("v", "text"))
	v := New(snap)
	maxInt := int(^uint(0) >> 1)
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("Page(1, MaxInt) panicked: %v", recovered)
		}
	}()
	page := v.Page(1, maxInt)
	assertC2Indices(t, page, []int{1, 2})
}

func TestC2SortFilterPageRowsIdentity(t *testing.T) {
	snap := buildSnapshot([][]string{
		{"2", "a"},
		{"1", "b"},
		{"2", "c"},
		{"3", "d"},
		{"2", "e"},
	}, col("n", "int4"), col("label", "text"))
	original := make([][]string, len(snap.Rows))
	for i, row := range snap.Rows {
		original[i] = []string{row[0].Text, row[1].Text}
	}

	v := New(snap)
	if err := v.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	assertC2Labels(t, v.Rows(), []string{"b", "a", "c", "e", "d"})
	if err := v.Filter([]Filter{{Column: 0, Op: OpGe, Value: "2"}}); err != nil {
		t.Fatal(err)
	}
	assertC2Indices(t, v.Rows(), []int{0, 2, 4, 3})
	assertC2Labels(t, v.Rows(), []string{"a", "c", "e", "d"})

	page := v.Page(1, 2)
	assertC2Indices(t, page, []int{2, 4})
	for _, row := range page {
		if row.RowID != RowID(row.Index) {
			t.Fatalf("RowID %q does not match original index %d", row.RowID, row.Index)
		}
	}
	if pos, ok := v.RowIndexOf("r2"); !ok || pos != 1 {
		t.Fatalf("RowIndexOf(r2) = %d, %v; want 1, true", pos, ok)
	}
	if pos, ok := v.RowIndexOf("r1"); ok || pos != -1 {
		t.Fatalf("filtered-out RowID r1 = %d, %v; want -1, false", pos, ok)
	}

	assertC2Indices(t, v.Page(3, 10), []int{3})
	if page := v.Page(4, 1); len(page) != 0 {
		t.Fatalf("offset at end returned %d rows", len(page))
	}
	if page := v.Page(99, 1); len(page) != 0 {
		t.Fatalf("offset beyond end returned %d rows", len(page))
	}
	if page := v.Page(0, 0); len(page) != 0 {
		t.Fatalf("zero limit returned %d rows", len(page))
	}

	for i, row := range snap.Rows {
		if row[0].Text != original[i][0] || row[1].Text != original[i][1] {
			t.Fatalf("snapshot row %d changed: got %q,%q want %q,%q", i, row[0].Text, row[1].Text, original[i][0], original[i][1])
		}
	}
}

func TestC2EmptyViewAndReset(t *testing.T) {
	snap := buildSnapshot([][]string{{"1"}, {"2"}}, col("n", "int4"))
	v := New(snap)
	if err := v.Filter([]Filter{{Column: 0, Op: OpEq, Value: "missing"}}); err != nil {
		t.Fatal(err)
	}
	if v.Total() != 0 || len(v.Rows()) != 0 || len(v.Page(0, 10)) != 0 {
		t.Fatalf("empty view returned rows: total=%d", v.Total())
	}
	v.Reset()
	assertC2Indices(t, v.Rows(), []int{0, 1})
}

func assertC2Indices(t *testing.T, rows []PageRow, want []int) {
	t.Helper()
	if len(rows) != len(want) {
		t.Fatalf("row count = %d, want %d", len(rows), len(want))
	}
	for i, index := range want {
		if rows[i].Index != index {
			t.Fatalf("row %d index = %d, want %d", i, rows[i].Index, index)
		}
		if rows[i].RowID != fmt.Sprintf("r%d", index) {
			t.Fatalf("row %d RowID = %q, want r%d", i, rows[i].RowID, index)
		}
	}
}

func assertC2Labels(t *testing.T, rows []PageRow, want []string) {
	t.Helper()
	if len(rows) != len(want) {
		t.Fatalf("row count = %d, want %d", len(rows), len(want))
	}
	for i, label := range want {
		if got := rows[i].Cells[1].Text; got != label {
			t.Fatalf("row %d label = %q, want %q", i, got, label)
		}
	}
}
