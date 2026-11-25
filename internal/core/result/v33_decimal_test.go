package result

import (
	"reflect"
	"sort"
	"testing"

	"opstool/internal/core"
)

func v33DecimalCells(values ...string) []core.Cell {
	cells := make([]core.Cell, len(values))
	for i, value := range values {
		cells[i] = c8NumericCell(value)
	}
	return cells
}

func v33SortedDecimalTexts(cells []core.Cell) []string {
	sort.SliceStable(cells, func(i, j int) bool { return CompareCells(cells[i], cells[j], "numeric") < 0 })
	texts := make([]string, len(cells))
	for i := range cells {
		texts[i] = cells[i].Text
	}
	return texts
}

func TestV33C3456DecimalComparison(t *testing.T) {
	t.Run("C3456", func(t *testing.T) {
		smaller := "99999999999999999999999999999999999999999999999999"
		larger := "100000000000000000000000000000000000000000000000000"
		if CompareCells(c8NumericCell(smaller), c8NumericCell(larger), "numeric") != -1 || CompareCells(c8NumericCell(larger), c8NumericCell(smaller), "numeric") != 1 {
			t.Fatal("huge integer order is not exact")
		}
		if !MatchCell(c8NumericCell(larger+".0"), "numeric", Filter{Op: OpEq, Value: larger}) {
			t.Fatal("huge integer equivalent representation is not equal")
		}
	})
	t.Run("C3457", func(t *testing.T) {
		if CompareCells(c8NumericCell("0.100000000000000000000000000001"), c8NumericCell("0.100000000000000000000000000000"), "numeric") != 1 {
			t.Fatal("precise decimal order collapsed")
		}
		if !MatchCell(c8NumericCell("1.2300"), "numeric", Filter{Op: OpEq, Value: "1.23"}) {
			t.Fatal("decimal scale equivalence failed")
		}
	})
	t.Run("C3458", func(t *testing.T) {
		ordered := []string{"1e-9223372036854775809", "1e-9223372036854775808", "1e9223372036854775807", "1e9223372036854775808"}
		for i := 0; i+1 < len(ordered); i++ {
			if CompareCells(c8NumericCell(ordered[i]), c8NumericCell(ordered[i+1]), "numeric") != -1 {
				t.Fatalf("exponent boundary order failed: %q < %q", ordered[i], ordered[i+1])
			}
		}
		if CompareCells(c8NumericCell("2000e9223372036854775807"), c8NumericCell("2e9223372036854775810"), "numeric") != 0 {
			t.Fatal("extreme exponent equivalence failed")
		}
	})
	t.Run("C3459", func(t *testing.T) {
		zeros := []string{"-0", "+0", "0.0", "0e999999999999999999999"}
		for _, left := range zeros {
			for _, right := range zeros {
				if CompareCells(c8NumericCell(left), c8NumericCell(right), "numeric") != 0 {
					t.Fatalf("zero equivalence failed: %q / %q", left, right)
				}
			}
		}
		if CompareCells(c8NumericCell("-1e-999999999999999999999"), c8NumericCell("0"), "numeric") != -1 {
			t.Fatal("negative nonzero must sort below zero")
		}
	})
	t.Run("C3460", func(t *testing.T) {
		got := v33SortedDecimalTexts(v33DecimalCells("NaN", "10", "abc", "2", "nan", "1x"))
		want := []string{"2", "10", "1x", "NaN", "abc", "nan"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("mixed numeric order = %v, want %v", got, want)
		}
		if !MatchCell(c8NumericCell("NaN"), "numeric", Filter{Op: OpEq, Value: "nan"}) || MatchCell(c8NumericCell("NaN"), "numeric", Filter{Op: OpEq, Value: "0"}) {
			t.Fatal("invalid numeric equality classification failed")
		}
	})
}
