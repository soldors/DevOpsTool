package main

import (
	"slices"
	"testing"

	"opstool/internal/core"
	coreview "opstool/internal/core/result"
)

func cell(txt string) core.Cell { return core.Cell{Text: txt, Value: txt} }

func TestD20NumberDisplayExact(t *testing.T) {
	// 本线显示：精确（不丢精度、不强制两位）。
	cases := map[string]string{
		"0.123456":              "0.123456",
		"9223372036854775807":   "9,223,372,036,854,775,807",
		"9999999999999999999.5": "9,999,999,999,999,999,999.5",
		"-0.001":                "-0.001",
		"123456789012345678":    "123,456,789,012,345,678",
	}
	for in, want := range cases {
		if got := formatNumber(in); got != want {
			t.Fatalf("display %q => %q want %q", in, got, want)
		}
	}
}

// 极小负数/常规值：float64 尚可区分时应正确排序（确认不是全错，问题限大数/高精度）。
func TestD20SharedCompareNormalOk(t *testing.T) {
	if c := coreview.CompareCells(cell("-0.001"), cell("0"), "numeric"); c >= 0 {
		t.Fatalf("-0.001 should be < 0, got %d", c)
	}
	if c := coreview.CompareCells(cell("2"), cell("10"), "int4"); c >= 0 {
		t.Fatalf("2 should be < 10, got %d", c)
	}
}

func TestResultGridSortPreservesDecimalPrecision(t *testing.T) {
	result := liveSnapshot(&core.ResultSnapshot{
		Columns: []core.Column{{Name: "id", TypeName: "int8"}, {Name: "amount", TypeName: "numeric"}, {Name: "scope", TypeName: "text"}},
		Rows: []core.Row{
			{cell("9007199254740993"), cell("0.10000000000000001"), cell("visible")},
			{cell("9007199254740992"), cell("0.1"), cell("visible")},
			{cell("9007199254740991"), cell("0"), cell("other")},
			{{}, {}, cell("visible")},
		},
	})
	demo := *result
	demo.rows = visibleRows(result, viewState{})
	demo.raw = nil
	demo.nulls = []map[string]bool{nil, nil, nil, {"0": true, "1": true}}
	for _, tc := range []struct {
		name   string
		result *resultSnapshot
	}{
		{name: "live", result: result},
		{name: "demo", result: &demo},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, col := range []string{"0", "1"} {
				view := viewState{filter: "visible", sortKey: col, sortAsc: true}
				if got, want := visibleRowOrder(tc.result, view), []int{3, 1, 0}; !slices.Equal(got, want) {
					t.Errorf("ascending visible rows for %s = %v, want %v", col, got, want)
				}
				view.sortAsc = false
				if got, want := visibleRowOrder(tc.result, view), []int{0, 1, 3}; !slices.Equal(got, want) {
					t.Errorf("descending visible rows for %s = %v, want %v", col, got, want)
				}
			}
		})
	}
}
