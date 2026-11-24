package result

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func night30Cell(text string) core.Cell { return core.Cell{Value: text, Text: text} }

func TestNight30C3TimeTotalOrder(t *testing.T) {
	const typeName = "timestamptz"
	texts := []string{"", "invalid", "bad", "2024-01-01T00:30:00+01:00", "2023-12-31T23:30:00Z", "2024-01-01 07:30:00", "2024-01-02"}
	rows := make([][]string, len(texts)+1)
	rows[0] = []string{"␀", "null"}
	for i, text := range texts {
		rows[i+1] = []string{text, fmt.Sprintf("r%d", i)}
	}
	view := New(buildSnapshot(rows, col("ts", typeName), col("label", "text")))
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	want := []string{"null", "r3", "r4", "r5", "r6", "r0", "r2", "r1"}
	if got := night30Labels(view.Rows()); !reflect.DeepEqual(got, want) {
		t.Fatalf("ascending labels = %v, want %v", got, want)
	}
	if err := view.Sort([]SortKey{{Column: 0, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	descWant := []string{"r1", "r2", "r0", "r6", "r5", "r3", "r4", "null"}
	if got := night30Labels(view.Rows()); !reflect.DeepEqual(got, descWant) {
		t.Fatalf("descending labels = %v, want %v", got, descWant)
	}

	all := append([]core.Cell{{Value: nil}}, night30Cells(texts)...)
	for _, a := range all {
		for _, b := range all {
			ab, ba := CompareCells(a, b, typeName), CompareCells(b, a, typeName)
			if ab != -ba {
				t.Fatalf("antisymmetry failed for %q/%q: %d/%d", a.Text, b.Text, ab, ba)
			}
			for _, c := range all {
				if ab <= 0 && CompareCells(b, c, typeName) <= 0 && CompareCells(a, c, typeName) > 0 {
					t.Fatalf("transitivity failed for %q/%q/%q", a.Text, b.Text, c.Text)
				}
			}
		}
	}

	lower := New(buildSnapshot(rows, col("ts", typeName), col("label", "text")))
	if err := lower.Filter([]Filter{{Column: 0, Op: OpGt, Value: "2023-12-31T23:30:00Z"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := night30Labels(lower.Rows()), []string{"r0", "r1", "r2", "r5", "r6"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("lower-bound filter = %v, want %v", got, want)
	}
	upper := New(buildSnapshot(rows, col("ts", typeName), col("label", "text")))
	if err := upper.Filter([]Filter{{Column: 0, Op: OpLt, Value: "2024-01-01T07:30:00+00:00"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := night30Labels(upper.Rows()), []string{"r3", "r4"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("upper-bound filter = %v, want %v", got, want)
	}
	naive, ok := parseTime("2024-01-01 07:30:00")
	if !ok || naive.Location() != time.UTC {
		t.Fatalf("naive timestamp source = %v, %v", naive, ok)
	}
}

func TestNight30C4PreciseNumericTotalOrder(t *testing.T) {
	texts := []string{
		"9007199254740992", "9007199254740993", "0.1", "0.10000000000000001",
		"1e100", "9e99", "1e999999999999999999999999", "9e999999999999999999999998",
		"-1e999999999999999999999999", "-0", "0.00", "1.0", "NaN", "Inf", "0x10", "1.2.3", "",
	}
	cells := night30Cells(texts)
	for _, a := range cells {
		for _, b := range cells {
			ab, ba := CompareCells(a, b, "numeric"), CompareCells(b, a, "numeric")
			if ab != -ba {
				t.Fatalf("antisymmetry failed for %q/%q: %d/%d", a.Text, b.Text, ab, ba)
			}
			for _, c := range cells {
				if ab <= 0 && CompareCells(b, c, "numeric") <= 0 && CompareCells(a, c, "numeric") > 0 {
					t.Fatalf("transitivity failed for %q/%q/%q", a.Text, b.Text, c.Text)
				}
			}
			_, aok := parseDecimal(a.Text)
			_, bok := parseDecimal(b.Text)
			if aok && bok {
				for _, op := range []CompareOp{OpEq, OpNe, OpLt, OpLe, OpGt, OpGe} {
					want := night30CompareMatch(ab, op)
					if got := MatchCell(a, "numeric", Filter{Op: op, Value: b.Text}); got != want {
						t.Fatalf("filter %s for %q/%q = %v, want %v", op, a.Text, b.Text, got, want)
					}
				}
			}
		}
	}
	if CompareCells(night30Cell("1.0"), night30Cell("1.00"), "numeric") != 0 ||
		!MatchCell(night30Cell("1.0"), "numeric", Filter{Op: OpEq, Value: "1.00"}) {
		t.Fatal("equivalent numeric representations disagree")
	}
	allocs := testing.AllocsPerRun(1000, func() {
		_ = CompareCells(night30Cell("0.10000000000000001"), night30Cell("0.1"), "numeric")
	})
	t.Logf("baseline numeric compare allocs/op=%.0f", allocs)
}

func night30Cells(texts []string) []core.Cell {
	out := make([]core.Cell, len(texts))
	for i, text := range texts {
		out[i] = night30Cell(text)
	}
	return out
}

func night30Labels(rows []PageRow) []string {
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.Cells[1].Text
	}
	return out
}

func night30CompareMatch(cmp int, op CompareOp) bool {
	switch op {
	case OpEq:
		return cmp == 0
	case OpNe:
		return cmp != 0
	case OpLt:
		return cmp < 0
	case OpLe:
		return cmp <= 0
	case OpGt:
		return cmp > 0
	case OpGe:
		return cmp >= 0
	default:
		return false
	}
}

func TestNight30C3TimeInvalidEquality(t *testing.T) {
	if !MatchCell(night30Cell("Not-A-Time"), "timestamptz", Filter{Op: OpEq, Value: "not-a-time"}) {
		t.Fatal("invalid time equality should remain case-insensitive text")
	}
	if MatchCell(night30Cell("Not-A-Time"), "timestamptz", Filter{Op: OpEq, Value: strings.TrimSpace("other")}) {
		t.Fatal("different invalid time text matched")
	}
}
