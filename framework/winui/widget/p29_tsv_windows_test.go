package widget

import (
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestP29ParseTSVQuotesNewlinesCRLFTrailingBlankEmptyAndLimits(t *testing.T) {
	good := []struct {
		name string
		in   string
		want [][]string
	}{
		{"crlf records", "a\tb\r\nc\td\r\n", [][]string{{"a", "b"}, {"c", "d"}}},
		{"lf records", "a\tb\nc\td\n", [][]string{{"a", "b"}, {"c", "d"}}},
		{"bare cr records", "a\tb\rc\td", [][]string{{"a", "b"}, {"c", "d"}}},
		{"trailing blank line padded", "a\tb\r\n\r\n", [][]string{{"a", "b"}, {"", ""}}},
		{"two trailing blank lines", "a\tb\r\n\r\n\r\n", [][]string{{"a", "b"}, {"", ""}, {"", ""}}},
		{"empty fields via tabs", "\t", [][]string{{"", ""}}},
		{"trailing empty field", "a\t", [][]string{{"a", ""}}},
		{"leading empty field", "\ta", [][]string{{"", "a"}}},
		{"quoted tab and newline", "\"a\tb\"\t\"c\r\nd\"", [][]string{{"a\tb", "c\r\nd"}}},
		{"doubled quotes and empty", "\"a\"\"b\"\t\"\"", [][]string{{"a\"b", ""}}},
		{"unquoted quote literal", "a\"b\tc", [][]string{{"a\"b", "c"}}},
		{"quoted bare cr and lf", "\"a\nb\"\t\"c\rd\"", [][]string{{"a\nb", "c\rd"}}},
		{"quoted empty single record", "\"\"\r\n", [][]string{{""}}},
		{"blank line is one empty field", "\r\n", [][]string{{""}}},
		{"two blank lines are two rows", "\n\n", [][]string{{""}, {""}}},
	}
	for _, tc := range good {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseTableTSV(tc.in, TableTextLimits{})
			if err != nil {
				t.Fatalf("ParseTableTSV(%q): %v", tc.in, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseTableTSV(%q)\n got=%#v\nwant=%#v", tc.in, got, tc.want)
			}
		})
	}
	bad := []struct {
		name string
		in   string
		want error
	}{
		{"empty input", "", ErrTableTSVEmpty},
		{"unterminated quote", "\"abc", ErrTableTSVQuote},
		{"characters after close quote", "\"a\"x\tb", ErrTableTSVQuote},
		{"unterminated with doubled quote", "\"a\"\"b", ErrTableTSVQuote},
		{"ragged columns", "a\tb\nc", ErrTableTSVRagged},
		{"ragged blank with spaces", "a\tb\n \n", ErrTableTSVRagged},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseTableTSV(tc.in, TableTextLimits{})
			if !errors.Is(err, tc.want) {
				t.Fatalf("ParseTableTSV(%q) err=%v want %v (got=%v)", tc.in, err, tc.want, got)
			}
		})
	}

	limitCases := []struct {
		name   string
		in     string
		limits TableTextLimits
	}{
		{"bytes", "abc", TableTextLimits{MaxBytes: 2}},
		{"rows", "a\nb", TableTextLimits{MaxRows: 1}},
		{"rows trailing blank", "a\r\n\r\n", TableTextLimits{MaxRows: 1}},
		{"columns", "a\tb", TableTextLimits{MaxCols: 1}},
		{"cells two by two", "a\tb\nc\td", TableTextLimits{MaxCells: 3}},
		{"cells trailing blank", "a\tb\r\n\r\n", TableTextLimits{MaxCells: 3}},
	}
	for _, tc := range limitCases {
		t.Run("limit "+tc.name, func(t *testing.T) {
			if _, err := ParseTableTSV(tc.in, tc.limits); !errors.Is(err, ErrTableTSVLimit) {
				t.Fatalf("err=%v want ErrTableTSVLimit", err)
			}
		})
	}
	// Exact limits accept; huge limits must not multiply untrusted counts.
	if rows, err := ParseTableTSV("a\tb\nc\td", TableTextLimits{MaxBytes: 7, MaxRows: 2, MaxCols: 2, MaxCells: 4}); err != nil || len(rows) != 2 {
		t.Fatalf("exact limits rejected: rows=%v err=%v", rows, err)
	}
	if rows, err := ParseTableTSV("a\tb", TableTextLimits{
		MaxBytes: math.MaxInt, MaxRows: math.MaxInt, MaxCols: math.MaxInt, MaxCells: math.MaxInt,
	}); err != nil || len(rows) != 1 || len(rows[0]) != 2 {
		t.Fatalf("huge limits overflow/reject: rows=%v err=%v", rows, err)
	}
	// 386-style overflow guard: never multiply rows*cols before proving it fits.
	if _, ok := tableCellCount36Safe(math.MaxInt, math.MaxInt, math.MaxInt); ok {
		t.Fatal("overflowing rows*cols accepted")
	}
	if _, ok := tableCellCount36Safe(46341, 46341, int(^uint32(0)>>1)); ok {
		t.Fatal("46341*46341 accepted as cells on int limit")
	}
	if n, ok := tableCellCount36Safe(2, 2, 4); !ok || n != 4 {
		t.Fatalf("2x2 count=%d ok=%v", n, ok)
	}
	if _, ok := tableCellCount36Safe(2, 2, 3); ok {
		t.Fatal("count over limit accepted")
	}
	if _, ok := tableCellCount36Safe(0, 2, 4); ok {
		t.Fatal("zero rows accepted")
	}
}
