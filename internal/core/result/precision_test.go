package result

import (
	"testing"

	"opstool/internal/core"
)

func TestC1ExactNumericCompare(t *testing.T) {
	cases := []struct {
		name, a, b, typeName string
		want                 int
	}{
		{"bigint above 2^53", "9007199254740993", "9007199254740992", "int8", 1},
		{"bigint reverse", "9007199254740992", "9007199254740993", "int8", -1},
		{"high precision decimal", "0.10000000000000001", "0.1", "numeric", 1},
		{"decimal reverse", "0.1", "0.10000000000000001", "numeric", -1},
		{"scientific notation", "1e100", "9e99", "numeric", 1},
		{"negative scientific", "-1e-100", "-0", "numeric", -1},
		{"same integer representation", "9007199254740993.0", "9007199254740993", "numeric", 0},
		{"same decimal representation", "1.0", "1.00", "numeric", 0},
		{"ordinary numeric order", "2", "10", "int4", -1},
		{"invalid numeric falls back to text", "abc", "12", "int4", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := core.Cell{Value: tc.a, Text: tc.a}
			b := core.Cell{Value: tc.b, Text: tc.b}
			if got := CompareCells(a, b, tc.typeName); got != tc.want {
				t.Fatalf("CompareCells(%q, %q, %q) = %d, want %d", tc.a, tc.b, tc.typeName, got, tc.want)
			}
		})
	}
}

func TestC1ExactNumericFilter(t *testing.T) {
	cases := []struct {
		name, text, typeName, value string
		op                          CompareOp
		want                        bool
	}{
		{"bigint greater", "9007199254740993", "int8", "9007199254740992", OpGt, true},
		{"bigint not less", "9007199254740993", "int8", "9007199254740992", OpLt, false},
		{"bigint equal", "9007199254740993", "int8", "9007199254740993.0", OpEq, true},
		{"bigint not equal", "9007199254740993", "int8", "9007199254740992", OpNe, true},
		{"decimal greater", "0.10000000000000001", "numeric", "0.1", OpGt, true},
		{"decimal range upper", "0.10000000000000001", "numeric", "0.1", OpLe, false},
		{"decimal equal representation", "1.00", "numeric", "1.0", OpEq, true},
		{"scientific range", "1e100", "numeric", "9e99", OpGe, true},
		{"negative range", "-1e-100", "numeric", "0", OpLt, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cell := core.Cell{Value: tc.text, Text: tc.text}
			filter := Filter{Column: 0, Op: tc.op, Value: tc.value}
			if got := MatchCell(cell, tc.typeName, filter); got != tc.want {
				t.Fatalf("MatchCell(%q, %q, %q, %q) = %v, want %v", tc.text, tc.typeName, tc.op, tc.value, got, tc.want)
			}
		})
	}
}

func TestC1ExactNumericSortAndSnapshot(t *testing.T) {
	t.Run("bigint", func(t *testing.T) {
		snap := buildSnapshot([][]string{
			{"9007199254740992", "base"},
			{"9007199254740993", "plus"},
			{"␀", "null"},
		}, col("n", "int8"), col("label", "text"))
		v := New(snap)
		if err := v.Sort([]SortKey{{Column: 0}}); err != nil {
			t.Fatal(err)
		}
		assertC1Labels(t, v.Page(0, 10), []string{"null", "base", "plus"})
		if err := v.Sort([]SortKey{{Column: 0, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		assertC1Labels(t, v.Page(0, 10), []string{"plus", "base", "null"})
		if snap.Rows[0][0].Text != "9007199254740992" || snap.Rows[1][0].Text != "9007199254740993" {
			t.Fatalf("snapshot text changed: %+v", snap.Rows)
		}
	})

	t.Run("decimal stable equal representations", func(t *testing.T) {
		snap := buildSnapshot([][]string{
			{"0.1", "a"},
			{"0.10000000000000001", "b"},
			{"1e-1", "c"},
			{"-1e-20", "neg"},
		}, col("n", "numeric"), col("label", "text"))
		v := New(snap)
		if err := v.Sort([]SortKey{{Column: 0}}); err != nil {
			t.Fatal(err)
		}
		assertC1Labels(t, v.Page(0, 10), []string{"neg", "a", "c", "b"})
		if err := v.Sort([]SortKey{{Column: 0, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		assertC1Labels(t, v.Page(0, 10), []string{"b", "a", "c", "neg"})
	})
}

func TestC1ExactNumericViewFilter(t *testing.T) {
	t.Run("bigint", func(t *testing.T) {
		snap := buildSnapshot([][]string{
			{"9007199254740993", "plus"},
			{"9007199254740992", "base"},
		}, col("n", "int8"), col("label", "text"))
		v := New(snap)
		if err := v.Filter([]Filter{{Column: 0, Op: OpGt, Value: "9007199254740992"}}); err != nil {
			t.Fatal(err)
		}
		assertC1Labels(t, v.Rows(), []string{"plus"})
	})

	t.Run("decimal", func(t *testing.T) {
		snap := buildSnapshot([][]string{
			{"0.10000000000000001", "precise"},
			{"0.1", "base"},
		}, col("n", "numeric"), col("label", "text"))
		v := New(snap)
		if err := v.Filter([]Filter{{Column: 0, Op: OpGt, Value: "0.1"}}); err != nil {
			t.Fatal(err)
		}
		assertC1Labels(t, v.Rows(), []string{"precise"})
	})
}

func assertC1Labels(t *testing.T, rows []PageRow, want []string) {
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
