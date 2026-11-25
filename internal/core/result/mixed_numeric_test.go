package result

import (
	"reflect"
	"testing"

	"opstool/internal/core"
)

func TestC8NumericOrderingProperties(t *testing.T) {
	cells := []core.Cell{
		c8NumericCell("2"), c8NumericCell("1x"), c8NumericCell("NaN"),
		c8NumericCell("10"), c8NumericCell(""), c8NumericCell("Inf"),
		c8NumericCell("0.1"), c8NumericCell("-Inf"), c8NumericCell("abc"),
		c8NumericCell("1e2"), c8NumericCell("-10"), c8NumericCell("  "),
		c8NumericCell("1/2"), c8NumericCell("9007199254740993"),
		c8NumericCell("-0"), c8NumericCell("0.0"), c8NumericCell("+0"), {},
		c8NumericCell("2.."), c8NumericCell("1p4"), c8NumericCell("0x10"),
		c8NumericCell("1e"), c8NumericCell("1e+"),
		c8NumericCell("-2000e9223372036854775807"),
		c8NumericCell("1e-9223372036854775809"), c8NumericCell("1e-9223372036854775808"),
		c8NumericCell("1e9223372036854775808"), c8NumericCell("2000e9223372036854775807"),
	}
	failures := 0
	for _, a := range cells {
		if got := CompareCells(a, a, "numeric"); got != 0 {
			t.Errorf("reflexivity %q: %d", a.Text, got)
		}
		for _, b := range cells {
			ab := CompareCells(a, b, "numeric")
			ba := CompareCells(b, a, "numeric")
			if ab != -ba {
				if failures < 20 {
					t.Errorf("antisymmetry %q,%q: %d vs %d", a.Text, b.Text, ab, ba)
				}
				failures++
			}
			for _, c := range cells {
				bc := CompareCells(b, c, "numeric")
				if ab <= 0 && bc <= 0 && CompareCells(a, c, "numeric") > 0 {
					if failures < 20 {
						t.Errorf("transitivity %q <= %q <= %q", a.Text, b.Text, c.Text)
					}
					failures++
				}
			}
		}
	}
	if failures != 0 {
		t.Fatalf("numeric ordering violations: %d", failures)
	}
}

func TestC8MixedNumericSortAndFilter(t *testing.T) {
	values := []string{
		"2", "1x", "NaN", "10", "", "Inf", "0.1", "-Inf", "abc", "1e2",
		"-10", "  ", "1/2", "9007199254740993", "-0", "0.0", "+0", "<NULL>",
		"2..", "1p4", "0x10", "1e", "1e+",
		"-2000e9223372036854775807", "1e-9223372036854775809",
		"1e-9223372036854775808", "1e9223372036854775808", "2000e9223372036854775807",
	}
	rows := make([]core.Row, len(values))
	for i, value := range values {
		rows[i] = core.Row{c8OptionalNumericCell(value)}
	}
	snap := &core.ResultSnapshot{Columns: []core.Column{{Name: "value", TypeName: "numeric"}}, Rows: rows}
	view := New(snap)
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"<NULL>", "-2000e9223372036854775807", "-10", "-0", "0.0", "+0",
		"1e-9223372036854775809", "1e-9223372036854775808", "0.1", "2", "10", "1e2", "9007199254740993",
		"1e9223372036854775808", "2000e9223372036854775807",
		"", "  ", "-Inf", "0x10", "1/2", "1e", "1e+", "1p4", "1x", "2..", "Inf", "NaN", "abc",
	}
	if got := c8ViewValues(view.Rows()); !reflect.DeepEqual(got, want) {
		t.Errorf("mixed sort = %q, want %q", got, want)
	}

	cells := c8PropertyCells()
	ops := []CompareOp{OpEq, OpNe, OpGt, OpGe, OpLt, OpLe}
	filterFailures := 0
	for _, a := range cells {
		if a.Value == nil {
			continue
		}
		for _, b := range cells {
			if b.Value == nil {
				continue
			}
			cmp := CompareCells(a, b, "numeric")
			for _, op := range ops {
				wantMatch := false
				switch op {
				case OpEq:
					wantMatch = cmp == 0
				case OpNe:
					wantMatch = cmp != 0
				case OpGt:
					wantMatch = cmp > 0
				case OpGe:
					wantMatch = cmp >= 0
				case OpLt:
					wantMatch = cmp < 0
				case OpLe:
					wantMatch = cmp <= 0
				}
				if got := MatchCell(a, "numeric", Filter{Op: op, Value: b.Text}); got != wantMatch {
					if filterFailures < 20 {
						t.Errorf("filter %q %s %q = %v, compare=%d", a.Text, op, b.Text, got, cmp)
					}
					filterFailures++
				}
			}
		}
	}
	if filterFailures != 0 {
		t.Errorf("numeric filter ordering violations: %d", filterFailures)
	}

	for _, invalid := range []string{"NaN", "Inf", "-Inf", "", "abc", "1x"} {
		for _, finite := range []string{"0", "2", "1e100"} {
			if CompareCells(c8NumericCell(invalid), c8NumericCell(finite), "numeric") == 0 {
				t.Errorf("%q must not equal finite %q", invalid, finite)
			}
			if MatchCell(c8NumericCell(invalid), "numeric", Filter{Op: OpEq, Value: finite}) {
				t.Errorf("%q must not filter-equal finite %q", invalid, finite)
			}
		}
	}
}

func TestC8InvalidNumericEqualityRemainsCaseInsensitive(t *testing.T) {
	a := c8NumericCell("NaN")
	b := c8NumericCell("nan")
	if !MatchCell(a, "numeric", Filter{Op: OpEq, Value: b.Text}) {
		t.Fatal("invalid numeric equality must retain text case folding")
	}
	if MatchCell(a, "numeric", Filter{Op: OpNe, Value: b.Text}) {
		t.Fatal("invalid numeric inequality must retain text case folding")
	}
}

func TestC8ExtremeDecimalOrder(t *testing.T) {
	for _, invalid := range []string{"2..", "1p4", "0x10", "1e", "1e+", "1/2"} {
		if _, ok := parseDecimal(invalid); ok {
			t.Errorf("parseDecimal(%q) accepted non-decimal syntax", invalid)
		}
	}
	ordered := []string{
		"-2000e9223372036854775807", "-10", "0", "1e-9223372036854775809",
		"1e-9223372036854775808", "0.1", "1e9223372036854775808", "2000e9223372036854775807",
	}
	for i := 0; i+1 < len(ordered); i++ {
		if got := CompareCells(c8NumericCell(ordered[i]), c8NumericCell(ordered[i+1]), "numeric"); got != -1 {
			t.Errorf("extreme order %q < %q = %d", ordered[i], ordered[i+1], got)
		}
	}
	for _, pair := range [][2]string{
		{"2000e9223372036854775807", "2e9223372036854775810"},
		{"1e-9223372036854775808", "10e-9223372036854775809"},
	} {
		if got := CompareCells(c8NumericCell(pair[0]), c8NumericCell(pair[1]), "numeric"); got != 0 {
			t.Errorf("extreme equality %q == %q = %d", pair[0], pair[1], got)
		}
	}
}

func TestC8NonNumericFallbackUnchanged(t *testing.T) {
	a := c8NumericCell("2")
	b := c8NumericCell("10")
	if got := CompareCells(a, b, "text"); got != 1 {
		t.Fatalf("text byte order = %d, want 1", got)
	}
	invalid := c8NumericCell("NaN")
	if got := CompareCells(a, invalid, "text"); got != -1 {
		t.Fatalf("text fallback = %d, want -1", got)
	}
	for _, typeName := range []string{"int8", "float8", "numeric", "decimal", "money"} {
		if got := CompareCells(a, b, typeName); got != -1 {
			t.Errorf("%s numeric order = %d, want -1", typeName, got)
		}
		if got := CompareCells(a, invalid, typeName); got != -1 {
			t.Errorf("%s mixed order = %d, want -1", typeName, got)
		}
	}
}

func c8NumericCell(text string) core.Cell {
	return core.Cell{Value: struct{}{}, Text: text}
}

func c8OptionalNumericCell(text string) core.Cell {
	if text == "<NULL>" {
		return core.Cell{}
	}
	return c8NumericCell(text)
}

func c8PropertyCells() []core.Cell {
	values := []string{"2", "10", "0.1", "1e2", "-0", "NaN", "Inf", "-Inf", "", "abc", "1x"}
	cells := make([]core.Cell, len(values))
	for i, value := range values {
		cells[i] = c8NumericCell(value)
	}
	return cells
}

func c8ViewValues(rows []PageRow) []string {
	values := make([]string, len(rows))
	for i, row := range rows {
		if row.Cells[0].Value == nil {
			values[i] = "<NULL>"
		} else {
			values[i] = row.Cells[0].Text
		}
	}
	return values
}
func TestBigintTypeAliasUsesNumericOrder(t *testing.T) {
	less := core.Cell{Value: "9007199254740992", Text: "9007199254740992"}
	greater := core.Cell{Value: "9007199254740993", Text: "9007199254740993"}
	if CompareCells(less, greater, "bigint") >= 0 ||
		CompareCells(core.Cell{Value: "9", Text: "9"}, core.Cell{Value: "10", Text: "10"}, "bigint") >= 0 {
		t.Fatal("bigint alias must use exact numeric order")
	}
	if !MatchCell(greater, "bigint", Filter{Op: OpGt, Value: less.Text}) {
		t.Fatal("bigint alias must use exact numeric range filtering")
	}
}
