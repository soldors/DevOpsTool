package result

import (
	"bytes"
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/export"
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
	t.Run("C3211", func(t *testing.T) { testV31C3211(t) })
	t.Run("C3212", func(t *testing.T) { testV31C3212(t) })
	t.Run("C3213", func(t *testing.T) { testV31C3213(t) })
	t.Run("C3214", func(t *testing.T) { testV31C3214(t) })
	t.Run("C3215", func(t *testing.T) { testV31C3215(t) })
	t.Run("C3216", func(t *testing.T) { testV31C3216(t) })
	t.Run("C3217", func(t *testing.T) { testV31C3217(t) })
	t.Run("C3218", func(t *testing.T) { testV31C3218(t) })
	t.Run("C3219", func(t *testing.T) { testV31C3219(t) })
	t.Run("C3220", func(t *testing.T) { testV31C3220(t) })
	t.Run("C3221", func(t *testing.T) { testV31C3221(t) })
	t.Run("C3222", func(t *testing.T) { testV31C3222(t) })
	t.Run("C3223", func(t *testing.T) { testV31C3223(t) })
	t.Run("C3224", func(t *testing.T) { testV31C3224(t) })
	t.Run("C3225", func(t *testing.T) { testV31C3225(t) })
	t.Run("C3226", func(t *testing.T) { testV31C3226(t) })
	t.Run("C3227", func(t *testing.T) { testV31C3227(t) })
	t.Run("C3228", func(t *testing.T) { testV31C3228(t) })
	t.Run("C3229", func(t *testing.T) { testV31C3229(t) })
	t.Run("C3230", func(t *testing.T) { testV31C3230(t) })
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

func testV31C3211(t *testing.T) {
	values := []string{
		"2024-01-01T00:30:00+01:00",
		"2023-12-31T23:30:00Z",
		"2024-01-01T07:30:00+08:00",
		"2023-12-31T18:30:00-05:00",
	}
	for _, left := range values {
		for _, right := range values {
			if CompareCells(v31Cell(left), v31Cell(right), "timestamptz") != 0 {
				t.Fatalf("same instant differs: %q and %q", left, right)
			}
		}
		if !MatchCell(v31Cell(left), "timestamptz", Filter{Op: OpEq, Value: values[1]}) {
			t.Fatalf("same-instant equality missed %q", left)
		}
	}
	assertV31Sorted(t, values, "timestamptz", values)
	t.Logf("offset_representations=%d instant_equal=true stable=true", len(values))
}

func testV31C3212(t *testing.T) {
	values := []string{
		"2024-01-01 00:00:00.099999999",
		"2024-01-01 00:00:00.1",
		"2024-01-01 00:00:00.100000000",
		"2024-01-01 00:00:00.100000001",
	}
	assertV31Sorted(t, []string{values[3], values[1], values[0], values[2]}, "timestamp", values)
	if CompareCells(v31Cell(values[1]), v31Cell(values[2]), "timestamp") != 0 {
		t.Fatal("equivalent fractional representations must compare equal")
	}
	if CompareCells(v31Cell(values[2]), v31Cell(values[3]), "timestamp") >= 0 {
		t.Fatal("nanosecond tail was lost")
	}
	if !MatchCell(v31Cell(values[3]), "timestamp", Filter{Op: OpGt, Value: values[2]}) {
		t.Fatal("fractional range filter mismatch")
	}
	t.Logf("fraction_digits=9 tail_delta=1ns exact=true")
}

func testV31C3213(t *testing.T) {
	assertV31Sorted(t, []string{"2024-01-03", "2024-01-01", "2024-01-02"}, "date",
		[]string{"2024-01-01", "2024-01-02", "2024-01-03"})
	assertV31Sorted(t, []string{"2024-01-01 10:00:00", "2024-01-01 09:00:00", "2024-01-01 08:00:00"}, "timestamp",
		[]string{"2024-01-01 08:00:00", "2024-01-01 09:00:00", "2024-01-01 10:00:00"})
	if CompareCells(v31Cell("2024-01-01"), v31Cell("2024-01-02"), "date") >= 0 ||
		CompareCells(v31Cell("2024-01-01 09:00:00"), v31Cell("2024-01-01 10:00:00"), "timestamp") >= 0 {
		t.Fatal("date/timestamp type-specific order mismatch")
	}
	t.Logf("date_order=calendar_day timestamp_without_timezone=wall_clock exact=true")
}

func testV31C3214(t *testing.T) {
	values := []string{
		"2024-01-01T00:00:00Z",
		"2024-01-01T01:00:00+01:00",
		"invalid",
		"2024-01-01T00:00:00Z-bad",
		"NOT-A-TIME",
	}
	assertV31Sorted(t, values, "timestamptz", []string{values[0], values[1], values[3], values[4], values[2]})
	for i, a := range values {
		for j, b := range values {
			ab := CompareCells(v31Cell(a), v31Cell(b), "timestamptz")
			if ab != -CompareCells(v31Cell(b), v31Cell(a), "timestamptz") {
				t.Fatalf("time antisymmetry violated at [%d,%d]", i, j)
			}
			for k, c := range values {
				if ab <= 0 && CompareCells(v31Cell(b), v31Cell(c), "timestamptz") <= 0 &&
					CompareCells(v31Cell(a), v31Cell(c), "timestamptz") > 0 {
					t.Fatalf("time transitivity violated at [%d,%d,%d]", i, j, k)
				}
			}
		}
	}
	t.Logf("valid_time_instants=2 invalid_text=3 valid_before_invalid=true transitivity=true")
}

func testV31C3215(t *testing.T) {
	snapshot := buildSnapshot([][]string{
		{"2024-01-01"}, {"2024-01-02"}, {"2024-01-03"}, {"2024-01-04"}, {"2024-01-05"},
	}, col("day", "date"))
	cases := []struct {
		op   CompareOp
		want []int
	}{
		{OpGe, []int{3, 4}},
		{OpLe, []int{0, 1, 2, 3}},
		{OpGt, []int{4}},
		{OpLt, []int{0, 1, 2}},
	}
	for _, tc := range cases {
		view := New(snapshot)
		if err := view.Filter([]Filter{{Column: 0, Op: tc.op, Value: "2024-01-04"}}); err != nil {
			t.Fatal(err)
		}
		assertV31Indices(t, view.Rows(), tc.want)
	}
	t.Logf("lower=2024-01-04 upper=2024-01-04 inclusive=ge,le exclusive=gt,lt")
}

func testV31C3216(t *testing.T) {
	rows := [][]string{{"␀"}, {""}, {"2024-01-01T00:00:00Z"}}
	snapshot := buildSnapshot(rows, col("ts", "timestamptz"))
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	page := view.Rows()
	if len(page) != 3 || page[0].Cells[0].Value != nil || page[1].Cells[0].Text != "2024-01-01T00:00:00Z" || page[2].Cells[0].Value == nil || page[2].Cells[0].Text != "" {
		t.Fatalf("NULL/empty/time display order = %+v", page)
	}
	view.Reset()
	if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: ""}}); err != nil {
		t.Fatal(err)
	}
	assertV31Indices(t, view.Rows(), []int{1})
	view.Reset()
	if err := view.Filter([]Filter{{Column: 0, Op: OpIsNull}}); err != nil {
		t.Fatal(err)
	}
	assertV31Indices(t, view.Rows(), []int{0})
	t.Logf("NULL_distinct_from_empty=true empty_invalid_time_sort_last=true")
}

func testV31C3217(t *testing.T) {
	snapshot := buildSnapshot([][]string{{"中文"}, {"😀"}, {"中文"}, {"😀"}}, col("label", "text"))
	for value, want := range map[string][]int{"中文": {0, 2}, "😀": {1, 3}} {
		view := New(snapshot)
		if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: value}}); err != nil {
			t.Fatal(err)
		}
		assertV31Indices(t, view.Rows(), want)
		for _, row := range view.Rows() {
			if pos, ok := view.RowIndexOf(row.RowID); !ok || pos < 0 || row.RowID != RowID(row.Index) {
				t.Fatalf("Unicode row identity mismatch: %+v pos=%d ok=%v", row, pos, ok)
			}
		}
	}
	t.Logf("chinese_source_indices=[0,2] supplementary_source_indices=[1,3] row_ids_stable=true")
}

func testV31C3218(t *testing.T) {
	cell := v31Cell("Alpha-beta 中文")
	for _, value := range []string{"ALPHA", "BETA", "中文"} {
		if !MatchCell(cell, "text", Filter{Op: OpContains, Value: value}) {
			t.Fatalf("case-insensitive contains missed %q", value)
		}
	}
	if !MatchCell(cell, "text", Filter{Op: OpPrefix, Value: "ALPHA-"}) ||
		!MatchCell(cell, "text", Filter{Op: OpEq, Value: "ALPHA-BETA 中文"}) {
		t.Fatal("prefix/equality case folding mismatch")
	}
	if MatchCell(v31Cell("Straße"), "text", Filter{Op: OpContains, Value: "STRASSE"}) {
		t.Fatal("contains unexpectedly performed full Unicode expansion")
	}
	t.Logf("contains=lowercase_substring prefix=lowercase_prefix equality=simple_unicode_fold")
}

func testV31C3219(t *testing.T) {
	values := []string{"\u00a0value", "\u2003value", "\tvalue", " value"}
	snapshot := buildSnapshot([][]string{{values[0]}, {values[1]}, {values[2]}, {values[3]}}, col("raw", "text"))
	before := append([]string(nil), values...)
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]Filter{{Column: 0, Op: OpContains, Value: "value"}}); err != nil {
		t.Fatal(err)
	}
	if view.Total() != len(values) {
		t.Fatalf("whitespace rows filtered: %d", view.Total())
	}
	for i, value := range before {
		if snapshot.Rows[i][0].Text != value {
			t.Fatalf("source whitespace changed at %d: %q", i, snapshot.Rows[i][0].Text)
		}
	}
	t.Logf("special_whitespace=NBSP,EM_SPACE,TAB,SPACE rows=4 raw_preserved=true")
}

func testV31C3220(t *testing.T) {
	snapshot := buildSnapshot([][]string{
		{"A", "10", "Alpha"},
		{"B", "20", "beta"},
		{"A", "5", "alphabet"},
		{"A", "20", "ALPINE"},
		{"B", "30", "gamma"},
		{"A", "20", "alpha"},
	}, col("category", "text"), col("score", "int4"), col("label", "text"))
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 1, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]Filter{
		{Column: 0, Op: OpEq, Value: "a"},
		{Column: 1, Op: OpGe, Value: "10"},
		{Column: 2, Op: OpContains, Value: "ALPH"},
	}); err != nil {
		t.Fatal(err)
	}
	assertV31Indices(t, view.Rows(), []int{5, 0})
	for _, row := range view.Rows() {
		if row.RowID != RowID(row.Index) {
			t.Fatalf("multi-predicate identity mismatch: %+v", row)
		}
	}
	t.Logf("predicates=3 expected_source_indices=[5,0] visible_order=[r5,r0]")
}

func testV31C3221(t *testing.T) {
	snapshot := buildSnapshot([][]string{
		{"1", "a"}, {"2", "b"}, {"1", "c"}, {"1", "d"},
	}, col("n", "int4"), col("label", "text"))
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	assertV31Indices(t, view.Rows(), []int{0, 2, 3, 1})
	for i, row := range view.Rows() {
		if row.RowID != RowID(row.Index) || row.Index != []int{0, 2, 3, 1}[i] {
			t.Fatalf("stable row identity changed: %+v", row)
		}
	}
	t.Logf("equal_value_source_order=[0,2,3] row_ids=[r0,r2,r3] stable=true")
}

func testV31C3222(t *testing.T) {
	snapshot := buildSnapshot([][]string{
		{"A", "2", "x"},
		{"B", "1", "y"},
		{"A", "2", "z"},
		{"A", "1", "w"},
		{"B", "2", "v"},
	}, col("group", "text"), col("n", "int4"), col("label", "text"))
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}, {Column: 1, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	assertV31Indices(t, view.Rows(), []int{0, 2, 3, 4, 1})
	view.Reset()
	if err := view.Sort([]SortKey{{Column: 0, Desc: true}, {Column: 1}}); err != nil {
		t.Fatal(err)
	}
	assertV31Indices(t, view.Rows(), []int{1, 4, 3, 0, 2})
	t.Logf("asc_desc_indices=[0,2,3,4,1] desc_asc_indices=[1,4,3,0,2]")
}

func testV31C3223(t *testing.T) {
	snapshot := &core.ResultSnapshot{
		Columns: []core.Column{{Name: "n", TypeName: "int4"}, {Name: "label", TypeName: "text"}, {Name: "amount", TypeName: "numeric"}},
		Rows: []core.Row{
			{},
			{{Value: "2", Text: "2"}},
			{{Value: "1", Text: "1"}, {Value: nil, Text: ""}, {Value: "", Text: ""}},
			{{Value: "2", Text: "2"}, {Value: "b", Text: "b"}, {Value: "10", Text: "10"}},
			{{Value: "2", Text: "2"}, {Value: "a", Text: "a"}, {Value: "2", Text: "2"}},
		},
	}
	before := make([]core.Row, len(snapshot.Rows))
	for i, row := range snapshot.Rows {
		before[i] = make(core.Row, len(row))
		copy(before[i], row)
	}
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 2}}); err != nil {
		t.Fatal(err)
	}
	assertV31Indices(t, view.Rows(), []int{0, 1, 4, 3, 2})
	view.Reset()
	if err := view.Filter([]Filter{{Column: 2, Op: OpIsNull}}); err != nil {
		t.Fatal(err)
	}
	assertV31Indices(t, view.Rows(), []int{0, 1})
	if !reflect.DeepEqual(snapshot.Rows, before) {
		t.Fatalf("short rows mutated: got=%+v want=%+v", snapshot.Rows, before)
	}
	t.Logf("short_rows=2 missing_amount_as_null=true no_panic=true snapshot_unchanged=true")
}

func testV31C3224(t *testing.T) {
	snapshot := &core.ResultSnapshot{
		Columns: []core.Column{
			{Name: "dup", TypeName: "int4"},
			{Name: "dup", TypeName: "text"},
			{Name: "tail", TypeName: "text"},
		},
		Rows: []core.Row{
			{{Value: "10", Text: "10"}, {Value: "x", Text: "x"}, {Value: "a", Text: "a"}},
			{{Value: "2", Text: "2"}, {Value: "y", Text: "y"}, {Value: "b", Text: "b"}},
		},
	}
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	assertV31Indices(t, view.Rows(), []int{1, 0})
	if err := view.Filter([]Filter{{Column: 1, Op: OpEq, Value: "Y"}}); err != nil {
		t.Fatal(err)
	}
	rows := view.Rows()
	if len(rows) != 1 || rows[0].Index != 1 || rows[0].Cells[0].Text != "2" || rows[0].Cells[1].Text != "y" || rows[0].Cells[2].Text != "b" {
		t.Fatalf("duplicate-name positional projection = %+v", rows)
	}
	t.Logf("duplicate_column_name=dup positions=0,1 selected_source_index=1 cells=2,y,b")
}

func testV31C3225(t *testing.T) {
	snapshot := buildSnapshot([][]string{{"3", "c"}, {"1", "a"}, {"2", "b"}}, col("n", "int4"), col("label", "text"))
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]Filter{{Column: 0, Op: OpGe, Value: "2"}}); err != nil {
		t.Fatal(err)
	}
	assertV31Indices(t, view.Rows(), []int{0, 2})
	view.Reset()
	assertV31Indices(t, view.Rows(), []int{0, 1, 2})
	if got := []string{view.Rows()[0].Cells[1].Text, view.Rows()[1].Cells[1].Text, view.Rows()[2].Cells[1].Text}; !reflect.DeepEqual(got, []string{"c", "a", "b"}) {
		t.Fatalf("reset labels = %q", got)
	}
	t.Logf("reset_total=3 source_indices=[0,1,2] labels=c,a,b")
}

func testV31C3226(t *testing.T) {
	snapshot := buildSnapshot([][]string{{"1", "a"}, {"2", "b"}, {"3", "c"}}, col("n", "int4"), col("label", "text"))
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	frozen := view.Rows()
	selected := frozen[1]
	if selected.RowID != "r1" {
		t.Fatalf("selected RowID = %q", selected.RowID)
	}
	if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: "1"}}); err != nil {
		t.Fatal(err)
	}
	if pos, ok := view.RowIndexOf(selected.RowID); ok || pos != -1 {
		t.Fatalf("filtered selection still visible: pos=%d ok=%v", pos, ok)
	}
	if frozen[1].RowID != selected.RowID || frozen[1].Cells[1].Text != "b" {
		t.Fatalf("consumer snapshot changed after filtering: %+v", frozen[1])
	}
	t.Logf("selected=r1 filtered_out=true RowIndexOf=-1 frozen_page_retained=true")
}

func testV31C3227(t *testing.T) {
	rows := make([][]string, 23)
	for i := range rows {
		rows[i] = []string{strings.Repeat("x", i+1)}
	}
	view := New(buildSnapshot(rows, col("value", "text")))
	for _, tc := range []struct {
		offset int
		limit  int
		want   int
	}{{0, 10, 10}, {10, 10, 10}, {20, 10, 3}, {20, 100, 3}, {23, 10, 0}} {
		page := view.Page(tc.offset, tc.limit)
		if len(page) != tc.want {
			t.Fatalf("Page(%d,%d) len=%d, want %d", tc.offset, tc.limit, len(page), tc.want)
		}
		for _, row := range page {
			if row.Index < tc.offset || row.Index >= tc.offset+tc.want {
				t.Fatalf("page row escaped bounds: %+v", row)
			}
		}
	}
	t.Logf("total=23 page_sizes=10,10,3 oversized_last_limit_clamped=3 past_end=0")
}

func testV31C3228(t *testing.T) {
	rows := make([][]string, 12)
	for i := range rows {
		rows[i] = []string{strings.Repeat("v", i+1)}
	}
	view := New(buildSnapshot(rows, col("value", "text")))
	page := view.Page(5, 5)
	selected := page[2]
	if selected.RowID != "r7" || selected.Index != 7 {
		t.Fatalf("selected row = %+v", selected)
	}
	larger := view.Page(0, 20)
	if len(larger) != 12 || larger[7].RowID != selected.RowID || larger[7].Index != selected.Index || larger[7].Cells[0].Text != selected.Cells[0].Text {
		t.Fatalf("larger page lost selection: selected=%+v got=%+v", selected, larger[7])
	}
	if pos, ok := view.RowIndexOf(selected.RowID); !ok || pos != 7 {
		t.Fatalf("selection position after page growth = %d,%v", pos, ok)
	}
	t.Logf("selected=r7 index=7 old_page=5..9 new_page=0..11 affiliation_retained=true")
}

func testV31C3229(t *testing.T) {
	snapshot := buildSnapshot([][]string{{"1"}, {"2"}, {"3"}}, col("n", "int4"))
	view := New(snapshot)
	if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: "missing"}}); err != nil {
		t.Fatal(err)
	}
	if view.Total() != 0 || view.Rows() != nil || view.Page(0, 10) != nil {
		t.Fatalf("empty view returned data: total=%d rows=%+v", view.Total(), view.Rows())
	}
	if pos, ok := view.RowIndexOf("r0"); ok || pos != -1 {
		t.Fatalf("empty view retained row identity: %d,%v", pos, ok)
	}
	view.Reset()
	assertV31Indices(t, view.Rows(), []int{0, 1, 2})
	t.Logf("filtered_all=true total=0 rows=nil page=nil reset_restores=3")
}

func testV31C3230(t *testing.T) {
	snapshot := buildSnapshot([][]string{{"1", "a"}, {"2", "b"}, {"3", "c"}, {"4", "d"}}, col("n", "int4"), col("label", "text"))
	view := New(snapshot)
	if err := view.Sort([]SortKey{{Column: 0, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	frozenRows := view.Rows()
	order := make([]int, len(frozenRows))
	for i, row := range frozenRows {
		order[i] = row.Index
	}
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "frozen-view.csv")
	service := export.NewService(core.NewDispatcher())
	if _, err := service.StartSync(context.Background(), export.Request{
		TargetPath: path, Snapshot: snapshot, Order: order, IncludeHeader: true,
	}); err != nil {
		t.Fatal(err)
	}
	service.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 3 || !bytes.Equal(data[:3], []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("export missing UTF-8 BOM")
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"n", "label"}, {"4", "d"}, {"3", "c"}, {"2", "b"}, {"1", "a"}}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("frozen export = %q, want %q", records, want)
	}
	t.Logf("frozen_order=[3,2,1,0] live_order=[0,1,2,3] csv_rows=d,c,b,a")
}

func assertV31Indices(t *testing.T, rows []PageRow, want []int) {
	t.Helper()
	got := make([]int, len(rows))
	for i, row := range rows {
		got[i] = row.Index
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("source indices = %v, want %v", got, want)
	}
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
