package widget

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func p29FilterGrid() *p29BasicGrid {
	return p29NewBasicGrid([]uint64{10, 20, 30, 40, 50, 60}, map[uint64]map[uint64]string{
		10: {1: "Alpha", 2: "研发组", 3: "待处理", 4: "a"},
		20: {1: "alpha", 2: "测试组", 3: "已完成", 4: "a"},
		30: {1: "ALPHA", 2: "研发组", 3: "已完成", 4: "b"},
		40: {1: "beta", 2: "研发组", 3: "待处理", 4: "b"},
		50: {1: "", 2: "", 3: "待处理", 4: "c"},
		60: {1: "gamma", 2: "设计组", 3: "已完成", 4: "c"},
	})
}

func p29ViewKeys(v *TableView) []uint64 {
	out := make([]uint64, 0, v.Len())
	for i := range v.Len() {
		out = append(out, v.RowKey(i))
	}
	return out
}

func TestP29ColumnFiltersMultiColumnCaseEmptyAndClear(t *testing.T) {
	g := p29FilterGrid()
	var v TableView

	// AND across columns: team contains 研发 and status exact 待处理.
	set, err := CompileColumnFilters([]ColumnFilter{
		{Column: 2, Text: "研发", Mode: FilterContains},
		{Column: 3, Text: "待处理", Mode: FilterExact},
	})
	if err != nil || set.Empty() || set.Len() != 2 {
		t.Fatalf("compile set: %+v err=%v", set, err)
	}
	// Precompiled set is reusable; Reset rebuilds from the source and reset
	// page offset.
	v.Page(2, 1)
	v.ResetFiltered(g, len(g.keys), set, nil, nil)
	if got := p29ViewKeys(&v); !slices.Equal(got, []uint64{10, 40}) || v.Count() != 2 || v.Len() != 2 {
		t.Fatalf("AND filter keys=%v count=%d len=%d", got, v.Count(), v.Len())
	}

	// Case-insensitive default: contains alpha matches Alpha/alpha/ALPHA.
	set, err = CompileColumnFilters([]ColumnFilter{{Column: 1, Text: "alpha", Mode: FilterContains}})
	if err != nil {
		t.Fatal(err)
	}
	v.ResetFiltered(g, len(g.keys), set, nil, nil)
	if got := p29ViewKeys(&v); !slices.Equal(got, []uint64{10, 20, 30}) {
		t.Fatalf("case-insensitive contains keys=%v", got)
	}
	// Case-sensitive contains distinguishes Alpha/alpha/ALPHA.
	set, err = CompileColumnFilters([]ColumnFilter{{Column: 1, Text: "alpha", Mode: FilterContains, CaseSensitive: true}})
	if err != nil {
		t.Fatal(err)
	}
	v.ResetFiltered(g, len(g.keys), set, nil, nil)
	if got := p29ViewKeys(&v); !slices.Equal(got, []uint64{20}) {
		t.Fatalf("case-sensitive contains keys=%v", got)
	}
	// Exact mode honors case options too.
	set, err = CompileColumnFilters([]ColumnFilter{{Column: 1, Text: "alpha", Mode: FilterExact}})
	if err != nil {
		t.Fatal(err)
	}
	v.ResetFiltered(g, len(g.keys), set, nil, nil)
	if got := p29ViewKeys(&v); !slices.Equal(got, []uint64{10, 20, 30}) {
		t.Fatalf("case-insensitive exact keys=%v", got)
	}
	set, err = CompileColumnFilters([]ColumnFilter{{Column: 1, Text: "Alpha", Mode: FilterExact, CaseSensitive: true}})
	if err != nil {
		t.Fatal(err)
	}
	v.ResetFiltered(g, len(g.keys), set, nil, nil)
	if got := p29ViewKeys(&v); !slices.Equal(got, []uint64{10}) {
		t.Fatalf("case-sensitive exact keys=%v", got)
	}

	// Empty semantics: FilterContains with empty text is cleared/unset, while
	// FilterExact with empty text explicitly matches empty cells.
	cleared, err := CompileColumnFilters([]ColumnFilter{
		{Column: 1, Text: "", Mode: FilterContains},
		{Column: 2, Text: "研发", Mode: FilterContains},
	})
	if err != nil || cleared.Len() != 1 {
		t.Fatalf("empty contains should be unset: %+v err=%v", cleared, err)
	}
	v.ResetFiltered(g, len(g.keys), cleared, nil, nil)
	if got := p29ViewKeys(&v); !slices.Equal(got, []uint64{10, 30, 40}) {
		t.Fatalf("empty contains restricted rows: %v", got)
	}
	emptyExact, err := CompileColumnFilters([]ColumnFilter{{Column: 1, Text: "", Mode: FilterExact}})
	if err != nil {
		t.Fatal(err)
	}
	v.ResetFiltered(g, len(g.keys), emptyExact, nil, nil)
	if got := p29ViewKeys(&v); !slices.Equal(got, []uint64{50}) || v.CellText(0, 1) != "" {
		t.Fatalf("exact empty filter keys=%v", got)
	}
	emptyExactAnd, err := CompileColumnFilters([]ColumnFilter{
		{Column: 1, Text: "", Mode: FilterExact},
		{Column: 2, Text: "", Mode: FilterContains}, // unset
	})
	if err != nil || emptyExactAnd.Len() != 1 {
		t.Fatalf("empty exact AND set: %+v err=%v", emptyExactAnd, err)
	}
	v.ResetFiltered(g, len(g.keys), emptyExactAnd, nil, nil)
	if got := p29ViewKeys(&v); !slices.Equal(got, []uint64{50}) {
		t.Fatalf("empty exact + empty contains keys=%v", got)
	}
	// Empty text with case-insensitive exact still matches only empty.
	emptyExactFold, err := CompileColumnFilters([]ColumnFilter{{Column: 1, Text: "", Mode: FilterExact}})
	if err != nil || !emptyExactFold.Match(g, 4) || emptyExactFold.Match(g, 0) {
		t.Fatalf("empty exact fold match wrong: %v", err)
	}

	// Clearing the combination releases conditions and restores all rows.
	set.Clear()
	if !set.Empty() || set.Len() != 0 || set.Match(g, 0) != true {
		t.Fatalf("clear set did not empty: %+v", set)
	}
	v.ResetFiltered(g, len(g.keys), set, nil, nil)
	if v.Count() != len(g.keys) || v.Len() != len(g.keys) || !slices.Equal(p29ViewKeys(&v), g.keys) {
		t.Fatalf("cleared filter did not restore rows: %v", p29ViewKeys(&v))
	}

	// Invalid definitions fail without producing a partially compiled set.
	for _, bad := range [][]ColumnFilter{
		{{Column: 0, Text: "x"}},
		{{Column: 1, Mode: ColumnFilterMode(9), Text: "x"}},
	} {
		if s, err := CompileColumnFilters(bad); !errors.Is(err, ErrTableFilterInvalid) || !s.Empty() {
			t.Fatalf("bad filter accepted: %+v err=%v", s, err)
		}
	}
	if (ColumnFilterSet{}).Match(nil, 0) || set.Match(g, -1) {
		t.Fatal("invalid Match accepted nil source or negative index")
	}
}

func TestP29FilteredViewStableSortPaginationAndKeep(t *testing.T) {
	g := p29NewBasicGrid([]uint64{6, 5, 4, 3, 2, 1}, map[uint64]map[uint64]string{
		1: {1: "x", 2: "A", 3: "p"}, 2: {1: "y", 2: "A", 3: "p"},
		3: {1: "x", 2: "B", 3: "p"}, 4: {1: "y", 2: "A", 3: "q"},
		5: {1: "x", 2: "A", 3: "q"}, 6: {1: "x", 2: "B", 3: "q"},
	})
	set, err := CompileColumnFilters([]ColumnFilter{{Column: 1, Text: "x", Mode: FilterExact}})
	if err != nil {
		t.Fatal(err)
	}
	// Keep excludes 5, compare sorts by column 2 with ties preserving source order.
	keep := func(i int) bool { return g.keys[i] != 5 }
	var v TableView
	v.ResetFiltered(g, len(g.keys), set, keep, func(a, b int) int {
		return strings.Compare(g.text[g.keys[a]][2], g.text[g.keys[b]][2])
	})
	// Matches in source order: 6(B),4? no 4 is y,3(B),5(excluded),1(A).
	// Stable sort: A(1), then B(6), B(3).
	if got := p29ViewKeys(&v); !slices.Equal(got, []uint64{1, 6, 3}) || v.Count() != 3 {
		t.Fatalf("stable filtered sort keys=%v count=%d", got, v.Count())
	}
	// Page resets with a new filtered Reset, never rescans on Page(0,0).
	v.Page(1, 1)
	if v.Len() != 1 || v.SourceIndex(0) != 0 || v.SourceIndex(1) != -1 || v.RowKey(0) != 6 {
		t.Fatalf("page mapping len=%d src0=%d src1=%d key=%d", v.Len(), v.SourceIndex(0), v.SourceIndex(1), v.RowKey(0))
	}
	g.resetCalls()
	v.Page(0, 0)
	if g.cellCalls != 0 || g.rowCalls != 0 || v.Len() != 3 {
		t.Fatalf("Page(0,0) rescanned source: rows=%d cells=%d len=%d", g.rowCalls, g.cellCalls, v.Len())
	}
	// A fresh ResetFiltered resets pagination to full filtered result and
	// evaluates the source exactly once.
	g.resetCalls()
	v.ResetFiltered(g, len(g.keys), set, keep, nil)
	if g.rowCalls != 0 || g.cellCalls == 0 {
		// RowKey is not required by Reset (it indexes by source index); CellText
		// must be evaluated once per source candidate.
		t.Fatalf("ResetFiltered call counts before reading keys: rows=%d cells=%d", g.rowCalls, g.cellCalls)
	}
	if got := p29ViewKeys(&v); !slices.Equal(got, []uint64{6, 3, 1}) {
		t.Fatalf("fresh filtered reset order=%v", got)
	}
	// Empty compile set with nil keep uses identity path and no index allocation.
	v.ResetFiltered(g, len(g.keys), ColumnFilterSet{}, nil, nil)
	if v.indices != nil || v.Count() != len(g.keys) || v.RowKey(2) != 4 {
		t.Fatalf("identity filtered reset did not use Reset identity path: indices=%v", v.indices)
	}
}
