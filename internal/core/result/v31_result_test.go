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
	t.Run("C3206", func(t *testing.T) { testV31C3206(t) })
	t.Run("C3207", func(t *testing.T) { testV31C3207(t) })
	t.Run("C3208", func(t *testing.T) { testV31C3208(t) })
	t.Run("C3209", func(t *testing.T) { testV31C3209(t) })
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

func testV31C3206(t *testing.T) {
	values := []string{
		"0.1000000000000000000000000001",
		"0.1000000000000000000000000002",
		"1.2300",
		"1.23",
	}
	rows := make([][]string, len(values))
	for i, value := range values {
		rows[i] = []string{value}
	}
	snapshot := buildSnapshot(rows, col("amount", "numeric"))
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	want := []string{values[0], values[1], values[2], values[3]}
	if got := v31ViewText(view); !reflect.DeepEqual(got, want) {
		t.Fatalf("decimal tail order = %q, want %q", got, want)
	}
	if err := view.Filter([]Filter{{Column: 0, Op: OpGt, Value: values[0]}}); err != nil {
		t.Fatal(err)
	}
	if got := v31ViewText(view); !reflect.DeepEqual(got, []string{values[1], values[2], values[3]}) {
		t.Fatalf("decimal tail filter = %q", got)
	}
	for i, value := range values {
		if snapshot.Rows[i][0].Text != value || snapshot.Rows[i][0].Value != value {
			t.Fatalf("raw decimal changed at %d: %+v", i, snapshot.Rows[i][0])
		}
	}
	t.Logf("tail_delta=1e-28 exact=true scale_equal=true raw_text_preserved=true")
}

func testV31C3207(t *testing.T) {
	values := []string{"␀", "2", "10", "-Inf", "Inf", "NaN", "nan"}
	assertV31Sorted(t, values, "numeric", []string{"", "2", "10", "-Inf", "Inf", "NaN", "nan"})
	if CompareCells(v31Cell("NaN"), v31Cell("2"), "numeric") <= 0 ||
		CompareCells(v31Cell("Inf"), v31Cell("NaN"), "numeric") >= 0 ||
		CompareCells(v31Cell("-Inf"), v31Cell("10"), "numeric") <= 0 {
		t.Fatal("invalid numeric category must follow every valid decimal")
	}
	view := New(buildSnapshot([][]string{{"NaN"}, {"nan"}, {"2"}}, col("n", "numeric")))
	if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: "NAN"}}); err != nil {
		t.Fatal(err)
	}
	if got := v31ViewText(view); !reflect.DeepEqual(got, []string{"NaN", "nan"}) {
		t.Fatalf("invalid numeric equality = %q", got)
	}
	t.Logf("category_order=NULL,valid_decimal,invalid_utf8_text; invalid=%q", []string{"-Inf", "Inf", "NaN", "nan"})
}

func testV31C3208(t *testing.T) {
	values := []string{"2", "10", "2..", "1p4", "0x10", "1e", "1e+", "abc", ""}
	want := []string{"2", "10", "", "0x10", "1e", "1e+", "1p4", "2..", "abc"}
	assertV31Sorted(t, values, "numeric", want)
	for _, a := range values {
		for _, b := range values {
			ab := CompareCells(v31Cell(a), v31Cell(b), "numeric")
			ba := CompareCells(v31Cell(b), v31Cell(a), "numeric")
			if ab != -ba {
				t.Fatalf("antisymmetry violated for %q and %q", a, b)
			}
			for _, c := range values {
				if ab <= 0 && CompareCells(v31Cell(b), v31Cell(c), "numeric") <= 0 &&
					CompareCells(v31Cell(a), v31Cell(c), "numeric") > 0 {
					t.Fatalf("transitivity violated for %q <= %q <= %q", a, b, c)
				}
			}
		}
	}
	t.Logf("mixed_values=%d valid_before_invalid=true antisymmetry=true transitivity=true", len(values))
}

func testV31C3209(t *testing.T) {
	for _, typeName := range []string{"bool", "boolean", "text"} {
		assertV31Sorted(t, []string{"2", "10"}, typeName, []string{"10", "2"})
		if got := CompareCells(v31Cell("2"), v31Cell("10"), typeName); got != 1 {
			t.Fatalf("%s numeric-looking text compare=%d, want UTF-8 byte order", typeName, got)
		}
	}
	assertV31Sorted(t, []string{"true", "false", "TRUE", "FALSE"}, "boolean", []string{"FALSE", "TRUE", "false", "true"})
	if !MatchCell(v31Cell("TRUE"), "boolean", Filter{Op: OpEq, Value: "true"}) ||
		!MatchCell(v31Cell("prefix-10"), "text", Filter{Op: OpContains, Value: "FIX-1"}) {
		t.Fatal("non-numeric text predicates changed")
	}
	t.Logf("bool_and_text_use_utf8=true numeric_looking_10_before_2=true case_fold_eq=true")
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
