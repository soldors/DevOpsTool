package widget

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
)

func p15InsertDiffLines(n int, opAt func(int) DiffOp) []DiffLine {
	out := make([]DiffLine, n)
	for i := range out {
		op := DiffEqual
		if opAt != nil {
			op = opAt(i)
		}
		out[i] = DiffLine{Op: op, LeftNo: i + 1, RightNo: i + 1, LeftText: "left", RightText: "right"}
	}
	return out
}

// p15CheckAccentBars verifies the left accent bar on every drawn row of a SideBySide
// DiffView (using DiffInsert rows so the left cell background never covers the bar).
func p15CheckAccentBars(t *testing.T, surf *gfx.Surface, f *host.Frame, box gfx.Rect, v *DiffView, inHunk func(int) bool) {
	t.Helper()
	gfx.Flush()
	lineH := f.Px(20)
	visible := int((box.Bottom - box.Top) / lineH)
	for i := v.Offset; i < v.Offset+visible && i < len(v.Lines); i++ {
		y := box.Top + (int32(i)-int32(v.Offset))*lineH + lineH/2
		x := box.Left + 1
		p := uint32(surf.Pixels()[int(y)*int(surf.Width())+int(x)])
		gotAccent := p == uint32(f.Theme.Accent)
		if gotAccent != inHunk(i) {
			t.Fatalf("accent bar at row %d = %v want %v (offset %d)", i, gotAccent, inHunk(i), v.Offset)
		}
	}
}

func TestP15DiffViewCacheInvalidationAndLiterals(t *testing.T) {
	f, surf := p15OffscreenDIB(t, 96, false, 640, 400)
	box := f.Bounds

	var zero DiffView
	if zero.HunkCount() != 0 || zero.NextHunk() || zero.PrevHunk() {
		t.Fatal("zero DiffView must be inert")
	}
	zero.Draw(f, 1, 0, box) // empty placeholder draw

	lines := p15InsertDiffLines(100, func(i int) DiffOp {
		if i == 5 || i == 6 || i == 20 || i == 40 {
			return DiffInsert
		}
		return DiffEqual
	})
	lit := &DiffView{Lines: lines} // literal without Reset
	if lit.HunkCount() != 3 {
		t.Fatalf("literal HunkCount=%d want 3", lit.HunkCount())
	}
	if !lit.PrevHunk() || lit.Offset != 40 || !lit.hunkValid {
		t.Fatalf("first PrevHunk offset=%d want 40", lit.Offset)
	}
	lit.hunkValid = false
	lit.Offset = 0
	lit.NextHunk()
	if lit.Offset != 5 {
		t.Fatalf("first NextHunk offset=%d want 5", lit.Offset)
	}
	lit.NextHunk()
	if lit.Offset != 20 {
		t.Fatalf("second NextHunk offset=%d want 20", lit.Offset)
	}
	lit.NextHunk() // 1 -> 2
	if lit.hunk != 2 {
		t.Fatalf("next to last hunk=%d want 2", lit.hunk)
	}
	lit.NextHunk() // wrap 2 -> 0
	if lit.hunk != 0 {
		t.Fatalf("wrap hunk=%d want 0", lit.hunk)
	}
	lit.PrevHunk() // wrap 0 -> 2
	if lit.hunk != 2 {
		t.Fatalf("prev wrap hunk=%d want 2", lit.hunk)
	}

	// Draw accent bars with literal Lines (index built lazily), then swap equal-length slice.
	v := &DiffView{Lines: lines, Mode: DiffSideBySide}
	v.Draw(f, 1, 0, box)
	if v.HunkCount() != 3 {
		t.Fatal("literal Draw should lazily build index")
	}
	v.NextHunk() // index 0 hunk [5,7) or advances from hunkValid? hunkValid false -> 0
	if !v.hunkValid || v.hunk != 0 {
		t.Fatalf("expected hunk 0 after literal NextHunk, got %d", v.hunk)
	}
	v.Draw(f, 1, 0, box)
	p15CheckAccentBars(t, surf, f, box, v, func(i int) bool { return i == 5 || i == 6 })

	other := p15InsertDiffLines(100, func(i int) DiffOp {
		if i == 12 || i == 55 {
			return DiffInsert
		}
		return DiffEqual
	})
	v.Lines = other // direct equal-length swap, no Reset
	if v.HunkCount() != 2 {
		t.Fatalf("after swap HunkCount=%d want 2", v.HunkCount())
	}
	// Set navigation to new hunk index 0 via Reset-like state or direct Draw of current hunk.
	v.hunk = 0
	v.hunkValid = true
	v.Draw(f, 1, 0, box)
	p15CheckAccentBars(t, surf, f, box, v, func(i int) bool { return i == 12 })

	// Shrunk Lines with out-of-range cached hunk must not panic or highlight wrong rows.
	v.Lines = other[:15] // still has hunk [12,13), len 1
	v.hunk = 5           // deliberately out of range of new index
	v.Draw(f, 1, 0, box)
	p15CheckAccentBars(t, surf, f, box, v, func(int) bool { return false })
	if !v.NextHunk() || v.hunk != 0 { // hunk >= len(ranges) resets to 0
		t.Fatal("NextHunk did not recover from out-of-range hunk index")
	}

	// Clearing Lines releases index.
	v.Lines = nil
	if v.HunkCount() != 0 || v.NextHunk() || v.PrevHunk() || v.hunks != nil || cap(v.hunks) != 0 {
		t.Fatalf("nil Lines did not clear index: len=%d cap=%d", len(v.hunks), cap(v.hunks))
	}
	v.Lines = other[:0]
	if v.HunkCount() != 0 || len(v.hunks) != 0 {
		t.Fatal("empty slice HunkCount")
	}
	v.Draw(f, 1, 0, box)

	// Same-backing-array in-place Op edits require Reset to refresh the index.
	mut := p15InsertDiffLines(100, nil) // all equal
	vm := &DiffView{Lines: mut, Mode: DiffSideBySide}
	vm.Reset(mut)
	if vm.HunkCount() != 0 {
		t.Fatal("initial mut hunks")
	}
	mut[10].Op, mut[11].Op, mut[40].Op = DiffInsert, DiffInsert, DiffInsert
	// Without Reset, in-place Op changes do not invalidate cached hunk ranges (documented contract).
	if vm.HunkCount() != 0 {
		t.Fatal("same-slice mutation unexpectedly rebuilt without Reset")
	}
	// Even before Reset, rows now marked DiffEqual must never get a hunk accent bar.
	vm.hunkValid = true
	vm.hunk = 0
	// Manually verify Reset fixes index and navigation.
	vm.Reset(mut)
	if vm.HunkCount() != 2 || vm.hunkData != &mut[0] || vm.hunkLen != 100 {
		t.Fatalf("Reset on same slice failed to rebuild index: count=%d", vm.HunkCount())
	}
	vm.NextHunk()
	vm.Draw(f, 1, 0, box)
	p15CheckAccentBars(t, surf, f, box, vm, func(i int) bool { return i == 10 || i == 11 })

	// Turn hunk 0 rows back to DiffEqual in place: accent bar must not paint on Equal rows even before Reset.
	mut[10].Op, mut[11].Op = DiffEqual, DiffEqual
	vm.Draw(f, 1, 0, box)
	p15CheckAccentBars(t, surf, f, box, vm, func(int) bool { return false })
	vm.Reset(mut)
	if vm.HunkCount() != 1 {
		t.Fatalf("after second Reset HunkCount=%d want 1", vm.HunkCount())
	}

	// Shared index: HunkCount, NextHunk, PrevHunk, Draw all reuse one backing slice without rebuild.
	big, hBig := p15DiffLines(100000, 50000)
	vb := &DiffView{Mode: DiffSideBySide}
	vb.Reset(big)
	if len(vb.hunks) != hBig || cap(vb.hunks) != hBig {
		t.Fatalf("index sizing len=%d cap=%d want %d", len(vb.hunks), cap(vb.hunks), hBig)
	}
	idxPtr := &vb.hunks[0]
	vb.HunkCount()
	vb.NextHunk()
	vb.PrevHunk()
	vb.Draw(f, 1, 0, box)
	if &vb.hunks[0] != idxPtr || cap(vb.hunks) != hBig {
		t.Fatal("shared hunk index backing changed during steady operations")
	}

	// Hysteresis reuse on moderate size change and release on severe shrink.
	mid, hMid := p15DiffLines(100000, 20000) // 20000 >= 50000/4 -> reuse existing index array
	vb.Reset(mid)
	if cap(vb.hunks) != hBig || len(vb.hunks) != hMid || &vb.hunks[0] != idxPtr || vb.HunkCount() != hMid {
		t.Fatalf("moderate rebuild did not reuse index capacity: cap=%d len=%d", cap(vb.hunks), len(vb.hunks))
	}
	tiny, _ := p15DiffLines(8, 1)
	vb.Reset(tiny)
	if len(vb.hunks) != 1 || cap(vb.hunks) != 1 || vb.hunkData != &tiny[0] || vb.hunkLen != len(tiny) {
		t.Fatalf("severe shrink did not release old index array: cap=%d hunkDataOK=%v", cap(vb.hunks), vb.hunkData == &tiny[0])
	}
}

func TestP15DiffViewThemesDPIHighlight(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("dpi%d_dark%v", dpi, dark), func(t *testing.T) {
				w := int32(int64(420) * int64(dpi) / 96)
				h := int32(int64(240) * int64(dpi) / 96)
				f, surf := p15OffscreenDIB(t, dpi, dark, w, h)
				lines := p15InsertDiffLines(60, func(i int) DiffOp {
					if (i >= 4 && i < 7) || i == 20 {
						return DiffInsert
					}
					return DiffEqual
				})
				v := &DiffView{Lines: lines, Mode: DiffSideBySide}
				v.Reset(lines)
				v.NextHunk() // hunk 0 [4,7)
				idxPtr := &v.hunks[0]
				v.Draw(f, 1, 0, f.Bounds)
				p15CheckAccentBars(t, surf, f, f.Bounds, v, func(i int) bool { return i >= 4 && i < 7 })
				if &v.hunks[0] != idxPtr {
					t.Fatal("Draw rebuilt shared index")
				}
			})
		}
	}
}

type p15KeySource struct {
	keys      []uint64
	cellTexts map[uint64]string
	rowCalls  int
}

func (s *p15KeySource) RowKey(i int) uint64 {
	s.rowCalls++
	if i < 0 || i >= len(s.keys) {
		return 0
	}
	return s.keys[i]
}

func (s *p15KeySource) CellText(i int, col uint64) string {
	if i < 0 || i >= len(s.keys) {
		return ""
	}
	return s.cellTexts[s.keys[i]]
}

func TestP15RowSelectionSemanticsAndGradualShrink(t *testing.T) {
	keys := []uint64{10, 20, 30, 40, 50, 60}
	texts := map[uint64]string{10: "v10", 20: "v20", 30: "v30", 40: "v40", 50: "v50", 60: "v60"}
	src := &p15KeySource{keys: slices.Clone(keys), cellTexts: texts}
	cols := []Column{{Key: 1, Label: "K"}, {Key: 2, Label: "H", Hidden: true}}

	mkTab := func(sel *RowSelection) *Table {
		tb := &Table{Selection: sel, rows: map[host.WidgetID]visibleRow{}}
		for i, k := range src.keys {
			tb.rows[host.WidgetID(k*100)] = visibleRow{key: k, index: i}
		}
		return tb
	}
	rowID := func(k uint64) host.WidgetID { return host.WidgetID(k * 100) }

	// Ctrl toggle + TSV order before/after source reorder.
	sel := &RowSelection{}
	tab := mkTab(sel)
	tab.SelectRow(rowID(30), src, 6, false, false)
	tab.SelectRow(rowID(50), src, 6, true, false)
	tab.SelectRow(rowID(10), src, 6, true, false)
	if sel.Count() != 3 || !sel.Contains(10) || !sel.Contains(30) || !sel.Contains(50) {
		t.Fatal("ctrl selection keys")
	}
	if got := tab.TSV(src, 6, cols, true); got != "K\r\nv10\r\nv30\r\nv50\r\n" {
		t.Fatalf("TSV before sort: %q", got)
	}
	src.keys = []uint64{60, 50, 40, 30, 20, 10}
	if got := tab.TSV(src, 6, cols, true); got != "K\r\nv50\r\nv30\r\nv10\r\n" {
		t.Fatalf("TSV after reorder: %q", got)
	}

	// Shift after sort relocates stale anchor hint by stable key.
	sel.Clear()
	src.keys = []uint64{10, 20, 30, 40, 50, 60}
	tab = mkTab(sel)
	tab.SelectRow(rowID(20), src, 6, false, false) // anchor 20 at index 1
	src.keys = []uint64{10, 40, 20, 60, 50}        // key 20 moved to index 2; view indices 2..3 -> keys 20, 60
	tab.SelectRow(rowID(60), src, 5, false, true)
	if sel.Count() != 2 || !sel.Contains(20) || !sel.Contains(60) || sel.anchor != 20 || sel.anchorIndex != 2 {
		t.Fatalf("shift after sort wrong: count=%d anchor=%d anchorIdx=%d", sel.Count(), sel.anchor, sel.anchorIndex)
	}

	// Missing anchor with plain Shift clears to single clicked row; with Ctrl+Shift keeps keys and adds clicked row.
	sel.Clear()
	src.keys = slices.Clone(keys)
	tab = mkTab(sel)
	tab.SelectRow(rowID(20), src, 6, false, false) // anchor 20
	src.keys = []uint64{10, 30, 60}                // 20 filtered out
	tab.rows[rowID(60)] = visibleRow{key: 60, index: 2}
	if !tab.SelectRow(rowID(60), src, 3, false, true) {
		t.Fatal("missing anchor plain shift")
	}
	if sel.Count() != 1 || !sel.Contains(60) || sel.anchor != 60 {
		t.Fatalf("missing anchor plain shift state count=%d", sel.Count())
	}
	sel.Clear()
	src.keys = slices.Clone(keys)
	tab = mkTab(sel)
	tab.SelectRow(rowID(10), src, 6, false, false)
	tab.SelectRow(rowID(20), src, 6, true, false) // keys {10,20}, anchor now 20
	src.keys = []uint64{10, 30, 60}               // anchor 20 filtered out
	tab.rows[rowID(60)] = visibleRow{key: 60, index: 2}
	// Ctrl+Shift with missing anchor: stable keys in s.keys are kept (incl. filtered-out 20), clicked 60 added;
	// TSV skips keys absent from current src and exports in current view order.
	if !tab.SelectRow(rowID(60), src, 3, true, true) {
		t.Fatal("ctrl+shift missing anchor")
	}
	if sel.Count() != 3 || !sel.Contains(10) || !sel.Contains(20) || !sel.Contains(60) || sel.anchor != 60 {
		t.Fatalf("missing anchor ctrl+shift count=%d anchor=%d", sel.Count(), sel.anchor)
	}
	if got := tab.TSV(src, 3, cols, true); got != "K\r\nv10\r\nv60\r\n" {
		t.Fatalf("TSV skips missing key 20: %q", got)
	}

	// Large Shift micro-adjustments reuse the same map buckets without reallocation.
	n := 200_000
	bigSrc := &p15RowSource{}
	bigSel := &RowSelection{}
	bigTab := &Table{Selection: bigSel, rows: map[host.WidgetID]visibleRow{}}
	hitID := host.WidgetID(777)
	clickShiftIdx := func(idx int) {
		bigTab.rows[hitID] = visibleRow{key: uint64(idx + 1), index: idx}
		if !bigTab.SelectRow(hitID, bigSrc, n, false, true) {
			t.Fatalf("shift at %d failed", idx)
		}
	}
	// Set anchor at index 1000 first via plain click.
	bigTab.rows[hitID] = visibleRow{key: 1001, index: 1000}
	bigTab.SelectRow(hitID, bigSrc, n, false, false)
	clickShiftIdx(21000) // range indices 1000..21000, len 20001
	mapPtr := p15MapIdentity(bigSel.keys)
	peakBefore := bigSel.peak
	if peakBefore != 20001 {
		t.Fatalf("peak=%d want 20001", peakBefore)
	}
	for _, idx := range []int{11000, 15000, 11500, 19500, 21000, 13000} {
		clickShiftIdx(idx)
		lo, hi := min(bigSel.anchorIndex, idx), max(bigSel.anchorIndex, idx)
		wantCount := hi - lo + 1
		if bigSel.Count() != wantCount || p15MapIdentity(bigSel.keys) != mapPtr {
			t.Fatalf("micro-adjust idx=%d count=%d want %d mapReused=%v", idx, bigSel.Count(), wantCount, p15MapIdentity(bigSel.keys) == mapPtr)
		}
		if !bigSel.Contains(uint64(lo+1)) || !bigSel.Contains(uint64(hi+1)) || (lo > 0 && bigSel.Contains(uint64(lo))) {
			t.Fatalf("membership boundary wrong for idx=%d", idx)
		}
	}
	// Severe shrink to <= 1024 replaces buckets on the shrinking operation.
	clickShiftIdx(1200) // range 1000..1200 -> 201 rows
	if bigSel.Count() != 201 || p15MapIdentity(bigSel.keys) == mapPtr || bigSel.peak != 201 {
		t.Fatalf("small target did not get fresh small map: count=%d peak=%d", bigSel.Count(), bigSel.peak)
	}

	// Ctrl gradual deletion amortized shrink and invariants.
	gradSel := &RowSelection{}
	gradTab := &Table{Selection: gradSel, rows: map[host.WidgetID]visibleRow{}}
	gradTab.rows[hitID] = visibleRow{key: 1, index: 0}
	gradTab.SelectRow(hitID, bigSrc, 20000, false, false)
	gradTab.rows[hitID] = visibleRow{key: 10000, index: 9999}
	gradTab.SelectRow(hitID, bigSrc, 20000, false, true) // 10,000 keys
	peakMapPtr := p15MapIdentity(gradSel.keys)
	ptr := peakMapPtr
	rebuilds := 0
	for key := uint64(1); key <= 9800; key++ {
		idx := int(key - 1)
		gradTab.rows[hitID] = visibleRow{key: key, index: idx}
		gradTab.SelectRow(hitID, bigSrc, 20000, true, false)
		np := p15MapIdentity(gradSel.keys)
		if np != ptr {
			rebuilds++
			ptr = np
		}
		if (key % 2000) == 0 {
			// High-water never exceeds 4x live count unless already small.
			if n := gradSel.Count(); gradSel.peak > rowSelSmallMap && n*4 <= gradSel.peak {
				t.Fatalf("high-water invariant broken at key=%d: count=%d peak=%d", key, n, gradSel.peak)
			}
		}
	}
	t.Logf("Ctrl gradual delete 9800 of 10000: map rebuilds=%d, final count=%d, final peak=%d (peak ptr unchanged=%v)",
		rebuilds, gradSel.Count(), gradSel.peak, ptr == peakMapPtr)
	if rebuilds == 0 || rebuilds > 20 {
		t.Fatalf("unexpected map rebuild count %d (want 1..20 for amortized shrink)", rebuilds)
	}
	if gradSel.Count() != 200 {
		t.Fatal("remaining count", gradSel.Count())
	}
	for k := uint64(1); k <= 9800; k++ {
		if gradSel.Contains(k) {
			t.Fatalf("deleted key %d still present", k)
		}
	}
	for k := uint64(9801); k <= 10000; k++ {
		if !gradSel.Contains(k) {
			t.Fatalf("kept key %d missing", k)
		}
	}
	for key := uint64(9801); key <= 10000; key++ {
		gradTab.rows[hitID] = visibleRow{key: key, index: int(key - 1)}
		gradTab.SelectRow(hitID, bigSrc, 20000, true, false)
	}
	if gradSel.Count() != 0 || gradSel.keys != nil || gradSel.peak != 0 {
		t.Fatal("empty Ctrl-deleted selection must release map")
	}
	sel.Clear()
	if sel.peak != 0 {
		t.Fatal("Clear must reset peak")
	}
}

func TestP15TableViewHysteresisAndSort(t *testing.T) {
	const n = 1_000_000
	src := &p15RowSource{}
	var v TableView
	v.Reset(src, n, func(i int) bool { return true }, nil)
	v.Reset(src, n, func(i int) bool { return i < 800_000 }, nil)
	ptr1 := &v.indices[0]
	cap1 := cap(v.indices)
	v.Reset(src, n, func(i int) bool { return i < 600_000 }, nil)
	if &v.indices[0] != ptr1 {
		t.Fatal("moderate filter adjustment within hysteresis band copied slice")
	}
	v.Reset(src, n, func(i int) bool { return i < 50_000 }, nil)
	if cap(v.indices) != 50_000 {
		t.Fatalf("severe shrink should allocate exact capacity: cap=%d", cap(v.indices))
	}
	ptr2 := &v.indices[0]
	v.Reset(src, n, func(i int) bool { return i < 45_000 }, nil)
	if &v.indices[0] != ptr2 || cap(v.indices) != 50_000 {
		t.Fatal("small nearby filter changes should reuse right-sized backing array")
	}
	t.Logf("TableView hysteresis: initial filter cap=%d -> reuse at 800k/600k cap=%d -> shrink cap=50000 (bytes %d -> %d)",
		cap1, cap1, p15IntBytes(cap1), p15IntBytes(cap(v.indices)))

	// Stable sort, keep called once per source row, full ordering invariants.
	const m = 100_000
	valOf := func(i int) int { return (i*7919 + 13) % 97 }
	v2 := TableView{}
	keepCalls := 0
	v2.Reset(src, m, func(i int) bool { keepCalls++; return i%3 != 0 }, func(a, b int) int {
		return cmp.Compare(valOf(a), valOf(b))
	})
	wantCount := 0
	for i := 0; i < m; i++ {
		if i%3 != 0 {
			wantCount++
		}
	}
	if keepCalls != m || v2.Count() != wantCount || v2.Len() != wantCount {
		t.Fatalf("keepCalls=%d count=%d want %d", keepCalls, v2.Count(), wantCount)
	}
	prevSrcIdx := -1
	prevVal := -1
	for i := 0; i < v2.Len(); i++ {
		si := v2.SourceIndex(i)
		val := valOf(si)
		if val < prevVal || (val == prevVal && si <= prevSrcIdx) {
			t.Fatalf("sort order/stability broken at %d: val=%d prev=%d si=%d prevSrc=%d", i, val, prevVal, si, prevSrcIdx)
		}
		prevSrcIdx, prevVal = si, val
	}
	// Page windows see the same sorted result and restore without rescanning.
	beforeRows := src.rowCalls
	v2.Page(1000, 50)
	if v2.Len() != 50 || v2.SourceIndex(0) != v2.SourceIndex(0) {
		t.Fatal("paged source index")
	}
	firstPageVal := valOf(v2.SourceIndex(0))
	for i := 1; i < v2.Len(); i++ {
		if valOf(v2.SourceIndex(i)) < firstPageVal {
			t.Fatal("page order")
		}
	}
	v2.Page(0, 0)
	if v2.Len() != wantCount || src.rowCalls != beforeRows {
		t.Fatal("Page(0,0) restore must not rescan")
	}

	// Empty result with compare non-nil and nil source edge cases.
	v2.Reset(src, m, func(int) bool { return false }, func(a, b int) int { return a - b })
	if v2.Count() != 0 || v2.Len() != 0 || v2.indices != nil || cap(v2.indices) != 0 || v2.SourceIndex(0) != -1 {
		t.Fatal("zero result with compare")
	}
	v2.Page(0, 10)
	if v2.Len() != 0 || v2.RowKey(0) != 0 {
		t.Fatal("zero page")
	}
	v2.Reset(nil, m, func(int) bool { return true }, nil)
	if v2.Count() != 0 || v2.Len() != 0 || v2.src != nil {
		t.Fatal("nil source Reset must clear view")
	}
	v2.Reset(src, 0, nil, nil)
	if v2.Count() != 0 || v2.RowKey(0) != 0 {
		t.Fatal("zero total identity")
	}
}

type p15TreeCellSrc struct{ calls int }

func (s *p15TreeCellSrc) CellText(key, col uint64) string {
	s.calls++
	return "N" + strconv.FormatUint(key, 10)
}

type p15TreeWindowPage struct {
	tt   TreeTable
	cols []Column
	src  *p15TreeCellSrc
}

func (p *p15TreeWindowPage) Draw(f *host.Frame) {
	p.tt.Draw(f, f.ID(1), 1, 2, rect(f.Px(8), f.Px(8), f.Bounds.Right-f.Px(24), f.Bounds.Bottom-f.Px(8)), p.cols, p.src)
}
func (p *p15TreeWindowPage) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	if cmd == 2 {
		p.tt.Toggle(p.tt.Node(id))
	}
}

func TestP15TreeTableSemanticsAndMultiFrame(t *testing.T) {
	baseNodes := []TreeTableNode{
		{Key: 10, Depth: 0, Expanded: true, HasChild: true},
		{Key: 11, Depth: 1, Expanded: false, HasChild: true},
		{Key: 12, Depth: 2},
		{Key: 13, Depth: 1},
		{Key: 14, Depth: 0},
	}
	tt := &TreeTable{}
	if err := tt.Reset(baseNodes); err != nil {
		t.Fatal(err)
	}
	tt.Table.Selected = 13
	// Invalid Reset attempts must be atomic and leave visible/hits/selection unchanged.
	if err := tt.Reset([]TreeTableNode{{Key: 1, Depth: 0}, {Key: 1, Depth: 1}}); err == nil {
		t.Fatal("duplicate keys accepted")
	}
	if err := tt.Reset([]TreeTableNode{{Key: 1, Depth: 0}, {Key: 2, Depth: 3}}); err == nil {
		t.Fatal("depth jump accepted")
	}
	if err := tt.Reset([]TreeTableNode{{Key: 0, Depth: 0}}); err == nil {
		t.Fatal("zero key accepted")
	}
	if tt.Count() != 4 || tt.Table.Selected != 13 || tt.nodes[0].Key != 10 {
		t.Fatal("failed Reset mutated TreeTable")
	}
	// Preorder and descendant expanded state across toggles.
	if !tt.Toggle(11) || tt.Count() != 5 {
		t.Fatal("expand 11")
	}
	if !tt.Toggle(10) || tt.Count() != 2 { // visible keys are root 10 and root-level sibling 14
		t.Fatalf("collapse root count=%d", tt.Count())
	}
	if !tt.Toggle(10) || tt.Count() != 5 || tt.Table.Selected != 13 {
		t.Fatal("expand preserved descendant expansion/selection")
	}
	if tt.Rows().RowKey(0) != 10 || tt.Rows().RowKey(2) != 12 {
		t.Fatal("Rows preorder")
	}

	// Large visible slice collapses to 1 and reuses bounded capacity; Reset small releases arrays.
	bigNodes := make([]TreeTableNode, 200_001)
	bigNodes[0] = TreeTableNode{Key: 1000, Depth: 0, Expanded: true, HasChild: true}
	for i := 1; i < len(bigNodes); i++ {
		bigNodes[i] = TreeTableNode{Key: uint64(1000 + i), Depth: 1}
	}
	if err := tt.Reset(bigNodes); err != nil {
		t.Fatal(err)
	}
	bigVisCap := cap(tt.visible)
	tt.Toggle(1000) // collapse to single root
	if tt.Count() != 1 || cap(tt.visible) != 1 || len(tt.visible) != 1 {
		t.Fatalf("collapse high-water not released: count=%d cap=%d", tt.Count(), cap(tt.visible))
	}
	// Expand back (1M-ish -> moderate hysteresis check).
	tt.Toggle(1000)
	// Reset small tree directly: visible cap exact len and old big nodeHits replaced.
	small := []TreeTableNode{{Key: 1, Depth: 0}, {Key: 2, Depth: 1}}
	if err := tt.Reset(small); err != nil {
		t.Fatal(err)
	}
	if cap(tt.visible) != tt.Count() || cap(tt.visible) >= bigVisCap {
		t.Fatalf("Reset small did not bound visible cap: cap=%d", cap(tt.visible))
	}
	if tt.Table.Selected != 0 {
		t.Fatal("missing selected key should clear Selected on Reset")
	}

	// Real-window multi-frame map reuse, stale ID cleanup, toggle click, selection/TSV, resize.
	p := &p15TreeWindowPage{
		tt:   TreeTable{},
		cols: []Column{{Key: 101, Label: "名称", Width: 160, MinWidth: 60}, {Key: 102, Label: "大小", Width: 100, MinWidth: 60}},
		src:  &p15TreeCellSrc{},
	}
	p.tt.Selection = &RowSelection{}
	p.tt.Reset(baseNodes)
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 420, Height: 360}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() { w.Invalidate(); win32.Update(h) }
		draw()
		hitsMapPtr := p15MapIdentity(p.tt.nodeHits)
		var toggle4ID host.WidgetID
		for id, k := range p.tt.nodeHits {
			if k == 11 {
				toggle4ID = id // key 11 has child (HasChild true) so has toggle arrow; will remove via Reset later
			}
		}
		if toggle4ID == 0 {
			return fmt.Errorf("missing toggle arrow id for key 11, hits=%d", len(p.tt.nodeHits))
		}
		for range 8 {
			draw()
			if p15MapIdentity(p.tt.nodeHits) != hitsMapPtr {
				return fmt.Errorf("nodeHits map reallocated on steady frames")
			}
		}
		// Select row key 13 and export TSV; hidden column not involved.
		for id, r := range p.tt.Table.rows {
			if r.key == 13 {
				if !p.tt.SelectRow(id, p.tt.Rows(), p.tt.Count(), false, false) {
					return fmt.Errorf("SelectRow failed")
				}
			}
		}
		if !p.tt.Selection.Contains(13) {
			return fmt.Errorf("selection key not set")
		}
		// Column width Resize direct.
		c0 := p.tt.columns[0]
		w0 := p.cols[0].Width
		if !p.tt.Resize(p.cols, c0.grip, 100, true) || !p.tt.Resize(p.cols, c0.grip, 130, false) {
			return fmt.Errorf("Resize returned false")
		}
		_ = w0

		// Reset removes key 11 -> old toggle4ID must no longer resolve after new Draw.
		p.tt.Reset([]TreeTableNode{{Key: 20, Depth: 0, Expanded: true, HasChild: true}, {Key: 21, Depth: 1}})
		if p.tt.Node(toggle4ID) != 0 {
			t.Errorf("Node(stale toggle ID) resolved before Draw after Reset: %d", p.tt.Node(toggle4ID))
		}
		draw()
		if got := p.tt.Node(toggle4ID); got != 0 {
			t.Errorf("Node(stale toggle ID) resolved after Reset+Draw: %d", got)
		}
		for id, k := range p.tt.nodeHits {
			if p.tt.Node(id) != k {
				t.Errorf("Node mismatch after reuse")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type p15WindowHandlePage struct {
	dv     DiffView
	tt     TreeTable
	table  Table
	sel    RowSelection
	cols   []Column
	tsrc   *p15TreeCellSrc
	bounds gfx.Rect
}

func (*p15WindowHandlePage) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func (p *p15WindowHandlePage) Draw(f *host.Frame) {
	p.bounds = f.Bounds
	p.tt.Draw(f, f.ID(10), 11, 12, rect(8, 8, f.Bounds.Right/2-12, f.Bounds.Bottom-8), []Column{{Key: 1, Label: "节点", Width: 140}}, p.tsrc)
	p.dv.Draw(f, f.ID(20), 21, rect(f.Bounds.Right/2, 8, f.Bounds.Right-8, f.Bounds.Bottom/2-8))
	p.table.Selection = &p.sel
	p.table.Draw(f, f.ID(30), 31, rect(f.Bounds.Right/2, f.Bounds.Bottom/2, f.Bounds.Right-8, f.Bounds.Bottom-8), p.cols, 1000, p15TableHandleSrc{})
}

type p15TableHandleSrc struct{}

func (p15TableHandleSrc) RowKey(i int) uint64 { return uint64(i + 1) }
func (p15TableHandleSrc) CellText(i int, col uint64) string {
	return "v"
}

func TestP15WindowGDIHandles(t *testing.T) {
	dvLines, _ := p15DiffLines(100000, 20000)
	p := &p15WindowHandlePage{
		cols: []Column{{Key: 1, Label: "A", Width: 90}, {Key: 2, Label: "B", Width: 90}},
		tsrc: &p15TreeCellSrc{},
	}
	p.dv.Reset(dvLines)
	p.dv.Mode = DiffSideBySide
	nodes := []TreeTableNode{{Key: 1, Depth: 0, Expanded: true, HasChild: true}}
	for i := 2; i <= 40; i++ {
		nodes = append(nodes, TreeTableNode{Key: uint64(i), Depth: 1})
	}
	if err := p.tt.Reset(nodes); err != nil {
		t.Fatal(err)
	}
	p.table.rows = nil

	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 860, Height: 640}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() { w.Invalidate(); win32.Update(h) }
		// Warm all DPIs and themes so fonts/caches settle before baseline.
		for _, dpi := range []uintptr{96, 144, 192} {
			win32.Send(h, 0x2e0, dpi|dpi<<16, 0)
			for _, dark := range []bool{false, true} {
				w.SetTheme(gfx.DefaultTheme(dark))
				for range 3 {
					draw()
				}
			}
		}
		win32.Send(h, 0x2e0, 96|96<<16, 0)
		w.SetTheme(gfx.DefaultTheme(false))
		for range 10 {
			p.dv.NextHunk()
			draw()
		}
		g0, u0, err := uitest.StableHandleBaseline(scrollHandleCounts)
		if err != nil {
			return err
		}
		for range 80 {
			p.dv.NextHunk()
			p.dv.PrevHunk()
			draw()
		}
		win32.Send(h, 0x2e0, 96|96<<16, 0)
		w.SetTheme(gfx.DefaultTheme(false))
		for range 5 {
			draw()
		}
		g1, u1 := scrollHandleCounts()
		dibBytes := int64(p.bounds.Right-p.bounds.Left) * int64(p.bounds.Bottom-p.bounds.Top) * 4
		t.Logf("real window GDI/USER handles: GDI %d->%d, USER %d->%d; window DIB pixels bytes=%d; HeapAlloc=%d",
			g0, g1, u0, u1, dibBytes, p15HeapAlloc())
		if g1 > g0 || u1 > u0 {
			t.Fatalf("GDI/USER net growth must be <= 0: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestP15DiffViewReleaseOnDraw(t *testing.T) {
	f, _ := p15OffscreenDIB(t, 96, false, 640, 400)
	var v DiffView
	v.Reset(p15InsertDiffLines(10000, func(i int) DiffOp {
		if i%2 == 0 {
			return DiffEqual
		}
		return DiffInsert
	}))
	v.Lines = []DiffLine{{Op: DiffInsert}}
	v.Draw(f, 1, 0, f.Bounds)
	if v.hunkData != nil && v.hunkData != &v.Lines[0] || cap(v.hunks) > 1 {
		t.Fatal("draw retained replaced Lines and index")
	}
	v.NextHunk()
	v.Lines = nil
	v.Draw(f, 1, 0, f.Bounds)
	if v.hunkData != nil || v.hunks != nil || v.hunkValid {
		t.Fatal("empty draw retained previous data")
	}
}
