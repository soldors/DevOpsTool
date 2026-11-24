package result

import (
	"reflect"
	"strings"
	"testing"
)

func TestNight30C34TextFilterUnicodeAndNull(t *testing.T) {
	snapshot := buildSnapshot([][]string{
		{"Alpha", "a"}, {"alphabet", "b"}, {"中文", "c"}, {"😀smile", "d"}, {"", "e"}, {"␀", "f"}, {" A ", "g"},
	}, col("s", "text"), col("id", "text"))
	cases := []struct {
		filter Filter
		want   []string
	}{
		{Filter{Column: 0, Op: OpContains, Value: "ALPH"}, []string{"a", "b"}},
		{Filter{Column: 0, Op: OpContains, Value: "😀"}, []string{"d"}},
		{Filter{Column: 0, Op: OpEq, Value: "中文"}, []string{"c"}},
		{Filter{Column: 0, Op: OpEq, Value: ""}, []string{"e"}},
		{Filter{Column: 0, Op: OpEq, Value: "a"}, []string{}},
		{Filter{Column: 0, Op: OpIsNull}, []string{"f"}},
		{Filter{Column: 0, Op: OpContains, Value: ""}, []string{"a", "b", "c", "d", "e", "g"}},
	}
	for _, tc := range cases {
		view := New(snapshot)
		if err := view.Filter([]Filter{tc.filter}); err != nil {
			t.Fatal(err)
		}
		ids := make([]string, len(view.Rows()))
		for i, row := range view.Rows() {
			ids[i] = row.Cells[1].Text
		}
		if !reflect.DeepEqual(ids, tc.want) {
			t.Fatalf("filter %+v = %v, want %v", tc.filter, ids, tc.want)
		}
	}
}

func TestNight30C35DateRangeAndInvalidBoundary(t *testing.T) {
	rows := [][]string{{"2024-01-01", "a"}, {"2024-01-01 00:00:00", "b"}, {"2024-01-02", "c"}, {"bad", "d"}, {"␀", "e"}}
	snapshot := buildSnapshot(rows, col("d", "date"), col("id", "text"))
	view := New(snapshot)
	if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: "2024-01-01T00:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := night30Labels(view.Rows()), []string{"a", "b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("date equality = %v, want %v", got, want)
	}
	view = New(snapshot)
	if err := view.Filter([]Filter{{Column: 0, Op: OpGe, Value: "2024-01-01"}, {Column: 0, Op: OpLt, Value: "2024-01-02"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := night30Labels(view.Rows()), []string{"a", "b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("date range = %v, want %v", got, want)
	}
	view = New(snapshot)
	if err := view.Filter([]Filter{{Column: 0, Op: OpLt, Value: "not-a-date"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := night30Labels(view.Rows()), []string{"a", "b", "c", "d"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("invalid upper boundary = %v, want %v", got, want)
	}
}

func TestNight30C37ExtremeLongExponents(t *testing.T) {
	exponent := strings.Repeat("9", 1000)
	values := []string{
		"1e" + exponent,
		"9.9e" + exponent,
		"-1e" + exponent,
		"-9.9e" + exponent,
		"0e" + exponent,
		"1e-" + exponent,
		"-1e-" + exponent,
	}
	wantOrder := []int{3, 2, 6, 4, 5, 0, 1}
	for i := 1; i < len(wantOrder); i++ {
		a, b := values[wantOrder[i-1]], values[wantOrder[i]]
		if got := CompareCells(night30Cell(a), night30Cell(b), "numeric"); got >= 0 {
			t.Fatalf("extreme order %q before %q = %d", a, b, got)
		}
		if got := CompareCells(night30Cell(b), night30Cell(a), "numeric"); got <= 0 {
			t.Fatalf("extreme reverse %q/%q = %d", b, a, got)
		}
	}
	a, aok := parseDecimal("1e" + exponent)
	b, bok := parseDecimal("10e" + strings.Repeat("9", 999) + "8")
	if cmp := CompareCells(night30Cell("1e"+exponent), night30Cell("10e"+strings.Repeat("9", 999)+"8"), "numeric"); cmp != 0 {
		t.Fatalf("equivalent extreme exponent representations disagree: cmp=%d a=%+v b=%+v ok=%v/%v", cmp, a, b, aok, bok)
	}
	if CompareCells(night30Cell("9.9e"+exponent), night30Cell("1e"+exponent), "numeric") <= 0 {
		t.Fatal("same-order extreme values should differ by decimal digits")
	}
	if !MatchCell(night30Cell("0e"+exponent), "numeric", Filter{Op: OpEq, Value: "-0"}) {
		t.Fatal("extreme exponent zero equality failed")
	}
}
