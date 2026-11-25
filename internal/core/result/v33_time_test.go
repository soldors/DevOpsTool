package result

import (
	"reflect"
	"sort"
	"testing"

	"opstool/internal/core"
)

func v33TimeCell(text string) core.Cell { return core.Cell{Value: text, Text: text} }

func TestV33C3461TimeComparison(t *testing.T) {
	t.Run("C3461", func(t *testing.T) {
		values := []string{"2024-01-01T00:30:00+01:00", "2023-12-31T23:30:00Z", "2024-01-01T07:30:00+08:00", "2023-12-31T18:30:00-05:00"}
		for _, left := range values {
			for _, right := range values {
				if CompareCells(v33TimeCell(left), v33TimeCell(right), "timestamptz") != 0 {
					t.Fatalf("same instant not equal: %q / %q", left, right)
				}
			}
		}
		if !MatchCell(v33TimeCell(values[0]), "timestamptz", Filter{Op: OpEq, Value: values[1]}) {
			t.Fatal("instant equality filter failed")
		}
	})
	t.Run("C3462", func(t *testing.T) {
		early := "2024-01-01T00:00:00Z"
		late := "2024-01-02T00:00:00Z"
		if CompareCells(v33TimeCell(early), v33TimeCell(late), "timestamptz") != -1 {
			t.Fatal("same wall clock on different dates collapsed")
		}
	})
	t.Run("C3463", func(t *testing.T) {
		early := "2024-01-01 00:00:00.099999999"
		late := "2024-01-01 00:00:00.100000000"
		if CompareCells(v33TimeCell(early), v33TimeCell(late), "timestamp") != -1 || MatchCell(v33TimeCell(early), "timestamp", Filter{Op: OpEq, Value: late}) {
			t.Fatal("fractional-second precision collapsed")
		}
		if !MatchCell(v33TimeCell("2024-01-01 00:00:00.1"), "timestamp", Filter{Op: OpEq, Value: late}) {
			t.Fatal("equivalent fractional representations not equal")
		}
	})
	t.Run("C3464", func(t *testing.T) {
		date := "2024-01-01"
		midnight := "2024-01-01T00:00:00Z"
		if CompareCells(v33TimeCell(date), v33TimeCell(midnight), "timestamptz") != 0 || !MatchCell(v33TimeCell(date), "date", Filter{Op: OpEq, Value: midnight}) {
			t.Fatal("date and midnight timestamp equality failed")
		}
		if CompareCells(v33TimeCell(date), v33TimeCell("2024-01-01T00:00:00.000000001Z"), "timestamptz") != -1 {
			t.Fatal("date must sort before a later timestamp")
		}
	})
	t.Run("C3465", func(t *testing.T) {
		cells := []core.Cell{v33TimeCell("NOT-A-TIME"), v33TimeCell("2024-01-01T00:00:00Z"), v33TimeCell("not-a-time"), v33TimeCell("bad")}
		sort.SliceStable(cells, func(i, j int) bool { return CompareCells(cells[i], cells[j], "timestamptz") < 0 })
		got := make([]string, len(cells))
		for i := range cells {
			got[i] = cells[i].Text
		}
		want := []string{"2024-01-01T00:00:00Z", "NOT-A-TIME", "bad", "not-a-time"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("mixed time order = %v, want %v", got, want)
		}
		if !MatchCell(v33TimeCell("NOT-A-TIME"), "timestamptz", Filter{Op: OpEq, Value: "not-a-time"}) {
			t.Fatal("invalid time text equality must remain case-insensitive")
		}
	})
}
