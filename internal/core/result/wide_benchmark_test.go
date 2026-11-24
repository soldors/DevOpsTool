package result

import (
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"testing"

	"opstool/internal/core"
)

const (
	c6Rows = 10_000
	c6Cols = 20
)

func TestC6WideExactAssertions(t *testing.T) {
	snap := buildC6Wide()
	v := New(snap)
	if err := v.Sort([]SortKey{{Column: 0}, {Column: 1, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	rows := v.Rows()
	pos01 := c6LabelPosition(rows, "r00001")
	pos03 := c6LabelPosition(rows, "r00003")
	if pos01 < 0 || pos03 < 0 || pos03 >= pos01 {
		t.Fatalf("high-precision decimal order wrong: r00003=%d r00001=%d", pos03, pos01)
	}
	pos02 := c6LabelPosition(rows, "r00002")
	pos04 := c6LabelPosition(rows, "r00004")
	if pos02 < 0 || pos04 < 0 || pos02 >= pos04 {
		t.Fatalf("same-value stable order wrong: r00002=%d r00004=%d", pos02, pos04)
	}
	if err := v.Filter([]Filter{{Column: 5, Op: OpLt, Value: "500"}}); err != nil {
		t.Fatal(err)
	}
	wantCount := c6ExpectedFilterCount(snap)
	if v.Total() != wantCount {
		t.Fatalf("filtered total = %d, want %d", v.Total(), wantCount)
	}
	last := v.Page(v.Total()-1, 1)
	if len(last) != 1 || last[0].RowID != RowID(last[0].Index) {
		t.Fatalf("last page identity wrong: %+v", last)
	}
	if pos, ok := v.RowIndexOf(last[0].RowID); !ok || pos != v.Total()-1 {
		t.Fatalf("last RowID position = %d, %v", pos, ok)
	}
	for i, row := range snap.Rows {
		if row[c6Cols-1].Text != fmt.Sprintf("r%05d", i) {
			t.Fatalf("snapshot row %d changed", i)
		}
	}

	baseline := New(snap)
	c6SortFloat64Baseline(baseline, []SortKey{{Column: 0}, {Column: 1, Desc: true}})
	baselineRows := baseline.Rows()
	base01 := c6LabelPosition(baselineRows, "r00001")
	base03 := c6LabelPosition(baselineRows, "r00003")
	if base01 < 0 || base03 < 0 || base01 >= base03 {
		t.Fatalf("baseline should demonstrate collapsed decimal order: r00001=%d r00003=%d", base01, base03)
	}
	t.Logf("exact decimal positions r00003=%d r00001=%d; float64 baseline r00001=%d r00003=%d", pos03, pos01, base01, base03)
}

func parseNumeric(text string) (*big.Rat, bool) {
	text = strings.TrimSpace(text)
	if strings.Contains(text, "/") {
		return nil, false
	}
	value, ok := new(big.Rat).SetString(text)
	return value, ok
}

func TestC6DecimalFastPathMatchesRat(t *testing.T) {
	values := []string{
		"0", "-0", "+0", "0.0", "1", "1.0", "1.00", "0.1", "0.10000000000000001",
		"1e-1", "10e-2", "-1e-100", "1e100", "9e99", "9007199254740992",
		"9007199254740993", ".5", "5.", "0001.0200", "-000.00100", "1E+3", "1e-3",
	}
	for _, left := range values {
		for _, right := range values {
			fastLeft, leftOK := parseDecimal(left)
			fastRight, rightOK := parseDecimal(right)
			if !leftOK || !rightOK {
				t.Fatalf("fast parser rejected %q or %q", left, right)
			}
			ratLeft, leftOK := parseNumeric(left)
			ratRight, rightOK := parseNumeric(right)
			if !leftOK || !rightOK {
				t.Fatalf("Rat parser rejected %q or %q", left, right)
			}
			if got, want := fastLeft.compare(fastRight), ratLeft.Cmp(ratRight); got != want {
				t.Fatalf("fast compare(%q, %q) = %d, Rat = %d", left, right, got, want)
			}
		}
	}
}

func BenchmarkC6WideFloat64Baseline(b *testing.B) {
	snap := buildC6Wide()
	keys := []SortKey{{Column: 0}, {Column: 1, Desc: true}}
	filters := []Filter{{Column: 5, Op: OpLt, Value: "500"}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v := New(snap)
		c6SortFloat64Baseline(v, keys)
		c6FilterFloat64Baseline(v, filters)
		_ = v.Page(0, 50)
	}
}

func BenchmarkC6WideExact(b *testing.B) {
	snap := buildC6Wide()
	keys := []SortKey{{Column: 0}, {Column: 1, Desc: true}}
	filters := []Filter{{Column: 5, Op: OpLt, Value: "500"}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v := New(snap)
		if err := v.Sort(keys); err != nil {
			b.Fatal(err)
		}
		if err := v.Filter(filters); err != nil {
			b.Fatal(err)
		}
		_ = v.Page(0, 50)
	}
}

func buildC6Wide() *core.ResultSnapshot {
	columns := make([]core.Column, c6Cols)
	for c := range columns {
		typeName := "int4"
		switch c {
		case 0:
			typeName = "int8"
		case 1:
			typeName = "numeric"
		case c6Cols - 1:
			typeName = "text"
		}
		columns[c] = core.Column{Name: fmt.Sprintf("c%d", c), TypeName: typeName}
	}
	rows := make([]core.Row, c6Rows)
	decimal := []string{"0.1", "0.10000000000000001", "1e-1", "-0.001", "2", "10"}
	for r := range rows {
		row := make(core.Row, c6Cols)
		switch r {
		case 0:
			row[0] = core.Cell{Value: nil, Text: ""}
		case 1, 3:
			row[0] = c6Cell("9007199254740992")
		case 2, 4:
			row[0] = c6Cell("9007199254740993")
		default:
			row[0] = c6Cell(fmt.Sprintf("%d", int64(9007199254740994)+int64((r*17)%1000)))
		}
		switch r {
		case 1, 2, 4:
			row[1] = c6Cell("0.1")
		case 3:
			row[1] = c6Cell("0.10000000000000001")
		default:
			row[1] = c6Cell(decimal[r%len(decimal)])
		}
		for c := 2; c < c6Cols-1; c++ {
			row[c] = c6Cell(fmt.Sprintf("%d", (r*31+c*7)%1000))
		}
		row[c6Cols-1] = c6Cell(fmt.Sprintf("r%05d", r))
		rows[r] = row
	}
	return &core.ResultSnapshot{RunID: core.NewRunID(), Columns: columns, Rows: rows}
}

func c6Cell(text string) core.Cell {
	return core.Cell{Value: text, Text: text}
}

func c6ExpectedFilterCount(snap *core.ResultSnapshot) int {
	count := 0
	for _, row := range snap.Rows {
		value, err := strconv.Atoi(row[5].Text)
		if err == nil && value < 500 {
			count++
		}
	}
	return count
}

func c6LabelPosition(rows []PageRow, label string) int {
	for i, row := range rows {
		if row.Cells[c6Cols-1].Text == label {
			return i
		}
	}
	return -1
}

func c6SortFloat64Baseline(v *View, keys []SortKey) {
	sort.SliceStable(v.order, func(x, y int) bool {
		a, b := v.snap.Rows[v.order[x]], v.snap.Rows[v.order[y]]
		for _, key := range keys {
			cmp := c6CompareFloat64Baseline(a[key.Column], b[key.Column], v.snap.Columns[key.Column].TypeName)
			if cmp == 0 {
				continue
			}
			if key.Desc {
				return cmp > 0
			}
			return cmp < 0
		}
		return false
	})
}

func c6FilterFloat64Baseline(v *View, filters []Filter) {
	kept := v.order[:0]
	for _, rowIndex := range v.order {
		row := v.snap.Rows[rowIndex]
		matched := true
		for _, filter := range filters {
			if filter.Op != OpLt {
				panic("unsupported baseline filter")
			}
			left, leftErr := strconv.ParseFloat(strings.TrimSpace(row[filter.Column].Text), 64)
			right, rightErr := strconv.ParseFloat(strings.TrimSpace(filter.Value), 64)
			if leftErr != nil || rightErr != nil || !(left < right) {
				matched = false
				break
			}
		}
		if matched {
			kept = append(kept, rowIndex)
		}
	}
	v.order = kept
}

func c6CompareFloat64Baseline(a, b core.Cell, typeName string) int {
	if a.Value == nil && b.Value == nil {
		return 0
	}
	if a.Value == nil {
		return -1
	}
	if b.Value == nil {
		return 1
	}
	if isNumericType(typeName) {
		af, aerr := strconv.ParseFloat(strings.TrimSpace(a.Text), 64)
		bf, berr := strconv.ParseFloat(strings.TrimSpace(b.Text), 64)
		if aerr == nil && berr == nil {
			switch {
			case af < bf:
				return -1
			case af > bf:
				return 1
			default:
				return 0
			}
		}
	}
	return strings.Compare(a.Text, b.Text)
}
