package result

import (
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestV31C31Result(t *testing.T) {
	t.Run("C3201", func(t *testing.T) { testV31C3201(t) })
	t.Run("C3202", func(t *testing.T) { testV31C3202(t) })
	t.Run("C3203", func(t *testing.T) { testV31C3203(t) })
	t.Run("C3204", func(t *testing.T) { testV31C3204(t) })
	t.Run("C3205", func(t *testing.T) { testV31C3205(t) })
}

func testV31C3201(t *testing.T) {
	values := []string{"9007199254740991", "9007199254740992", "9007199254740993", "9007199254740994"}
	for _, typeName := range []string{"bigint", "int8"} {
		assertV31Sorted(t, values, typeName, values)
		cell := v31Cell(values[2])
		if !MatchCell(cell, typeName, Filter{Op: OpGt, Value: values[1]}) ||
			!MatchCell(cell, typeName, Filter{Op: OpLt, Value: values[3]}) ||
			MatchCell(cell, typeName, Filter{Op: OpEq, Value: values[1]}) {
			t.Fatalf("%s lost adjacent bigint ordering", typeName)
		}
	}
	snapshot := buildSnapshot([][]string{{values[2]}, {values[1]}}, col("n", "bigint"))
	before := snapshot.Rows[0][0]
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if snapshot.Rows[0][0] != before || view.Rows()[1].Cells[0].Text != values[2] {
		t.Fatalf("bigint raw text changed: snapshot=%+v rows=%+v", snapshot.Rows[0], view.Rows())
	}
	t.Logf("types=bigint,int8 boundary=9007199254740992..9007199254740993 exact=true raw_text=true")
}

func testV31C3202(t *testing.T) {
	cases := []struct {
		typeName string
		ordered  []string
	}{
		{"int4", []string{"-2147483648", "-2147483647", "0", "2147483646", "2147483647"}},
		{"int8", []string{"-9223372036854775808", "-9223372036854775807", "0", "9223372036854775806", "9223372036854775807"}},
	}
	for _, tc := range cases {
		input := append([]string(nil), tc.ordered...)
		for left, right := 0, len(input)-1; left < right; left, right = left+1, right-1 {
			input[left], input[right] = input[right], input[left]
		}
		assertV31Sorted(t, input, tc.typeName, tc.ordered)
		for i := 0; i+1 < len(tc.ordered); i++ {
			if !MatchCell(v31Cell(tc.ordered[i]), tc.typeName, Filter{Op: OpLt, Value: tc.ordered[i+1]}) {
				t.Fatalf("%s boundary %q not less than %q", tc.typeName, tc.ordered[i], tc.ordered[i+1])
			}
		}
		t.Logf("type=%s min=%s max=%s exact=true", tc.typeName, tc.ordered[0], tc.ordered[len(tc.ordered)-1])
	}
}

func testV31C3203(t *testing.T) {
	values := []string{"1", "1.0", "1.00", "10e-1", "0.1e1"}
	for i, left := range values {
		for _, right := range values {
			if got := CompareCells(v31Cell(left), v31Cell(right), "numeric"); got != 0 {
				t.Fatalf("equal representations %q and %q compare=%d", left, right, got)
			}
		}
		if !MatchCell(v31Cell(left), "numeric", Filter{Op: OpEq, Value: "1e0"}) ||
			MatchCell(v31Cell(left), "numeric", Filter{Op: OpNe, Value: "1e0"}) {
			t.Fatalf("equal representation %q filter mismatch", left)
		}
		if i > 0 && CompareCells(v31Cell(values[i-1]), v31Cell(left), "numeric") != 0 {
			t.Fatal("numeric equality not stable")
		}
	}
	assertV31Sorted(t, values, "numeric", values)
	t.Logf("representations=%q compare=0 stable=true filter_eq=true", values)
}

func testV31C3204(t *testing.T) {
	exponent := strings.Repeat("9", 100)
	previous := strings.Repeat("9", 99) + "8"
	previous2 := strings.Repeat("9", 99) + "7"
	values := []string{
		"-2e" + exponent,
		"-1e" + exponent,
		"-1e" + previous,
		"1e-" + exponent,
		"1e" + previous,
		"1e" + exponent,
		"2e" + exponent,
	}
	assertV31Sorted(t, []string{values[6], values[2], values[0], values[5], values[1], values[4], values[3]}, "numeric", values)
	for i, a := range values {
		for j, b := range values {
			for k, c := range values {
				if CompareCells(v31Cell(a), v31Cell(b), "numeric") <= 0 &&
					CompareCells(v31Cell(b), v31Cell(c), "numeric") <= 0 &&
					CompareCells(v31Cell(a), v31Cell(c), "numeric") > 0 {
					t.Fatalf("transitivity violated at [%d,%d,%d]", i, j, k)
				}
			}
		}
	}
	if CompareCells(v31Cell("1e"+previous), v31Cell("10e"+previous2), "numeric") != 0 {
		t.Fatal("long exponent equivalent representations are not equal")
	}
	t.Logf("exponent_digits=100 ordered_values=%d transitivity=true bigint_exponent=true", len(values))
}

func testV31C3205(t *testing.T) {
	values := []string{"-1", "-0", "+0", "0.0", "-0.000e999999999999999999999999", "1"}
	assertV31Sorted(t, values, "numeric", values)
	for _, zero := range values[1:5] {
		if CompareCells(v31Cell(zero), v31Cell("0"), "numeric") != 0 ||
			!MatchCell(v31Cell(zero), "numeric", Filter{Op: OpEq, Value: "0"}) ||
			MatchCell(v31Cell(zero), "numeric", Filter{Op: OpNe, Value: "0"}) {
			t.Fatalf("zero representation %q differs from zero", zero)
		}
	}
	view := New(buildSnapshot([][]string{{values[0]}, {values[1]}, {values[2]}, {values[3]}, {values[4]}, {values[5]}}, col("n", "numeric")))
	if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: "0"}}); err != nil {
		t.Fatal(err)
	}
	if got := v31ViewText(view); !reflect.DeepEqual(got, values[1:5]) {
		t.Fatalf("zero filter order = %q, want %q", got, values[1:5])
	}
	t.Logf("negative_zero=zero stable_order=true eq_zero_rows=4")
}

func v31Cell(text string) core.Cell {
	return core.Cell{Value: text, Text: text}
}

func v31ViewText(view *View) []string {
	rows := view.Rows()
	values := make([]string, len(rows))
	for i, row := range rows {
		values[i] = row.Cells[0].Text
	}
	return values
}

func assertV31Sorted(t *testing.T, input []string, typeName string, want []string) {
	t.Helper()
	rows := make([][]string, len(input))
	for i, value := range input {
		rows[i] = []string{value}
	}
	view := New(buildSnapshot(rows, col("value", typeName)))
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if got := v31ViewText(view); !reflect.DeepEqual(got, want) {
		t.Fatalf("%s sorted values = %q, want %q", typeName, got, want)
	}
}
