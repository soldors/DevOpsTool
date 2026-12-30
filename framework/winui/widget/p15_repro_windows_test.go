package widget

import (
	"fmt"
	"reflect"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

// p15RowSource is a million-capable TableRows with arithmetic stable keys.
type p15RowSource struct {
	rowCalls, cellCalls int
}

func (s *p15RowSource) RowKey(i int) uint64 { s.rowCalls++; return uint64(i) + 1 }
func (s *p15RowSource) CellText(i int, col uint64) string {
	s.cellCalls++
	return strconv.Itoa(int(col))
}

func p15MapIdentity(m any) uintptr {
	return uintptr(reflect.ValueOf(m).UnsafePointer())
}

func p15HeapAlloc() uint64 {
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.HeapAlloc
}

func p15IntBytes(capInts int) uint64 {
	return uint64(capInts) * uint64(strconv.IntSize/8)
}

// p15OffscreenDIB mirrors the audit fixture without host input state (cmd must be 0).
func p15OffscreenDIB(t testing.TB, dpi int32, dark bool, w, h int32) (*host.Frame, *gfx.Surface) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	s := gfx.NewDIB(0, w, h)
	if s == nil {
		t.Fatal("p15 DIB allocation failed")
	}
	t.Cleanup(s.Close)
	f := &host.Frame{
		DC: s.DC(), Bounds: rect(0, 0, w, h), DPI: dpi,
		Theme: gfx.DefaultTheme(dark), Fonts: gfx.NewFontSet(dpi, gfx.QualityStandard),
		Raster: &gfx.Raster{},
	}
	t.Cleanup(f.Raster.Close)
	t.Cleanup(f.Fonts.Close)
	return f, s
}

// p15DiffLines builds rows lines containing exactly wantHunks disjoint non-Equal
// single-line hunks separated by at least one DiffEqual line.
func p15DiffLines(rows, wantHunks int) ([]DiffLine, int) {
	if wantHunks > (rows+1)/2 {
		wantHunks = (rows + 1) / 2
	}
	lines := make([]DiffLine, rows)
	for i := range lines {
		lines[i] = DiffLine{Op: DiffEqual, LeftNo: i + 1, RightNo: i + 1, LeftText: "ab", RightText: "ab"}
	}
	if wantHunks > 0 {
		step := max(2, (rows-1)/wantHunks)
		for k := 0; k < wantHunks; k++ {
			idx := k * step
			lines[idx].Op = DiffModify
		}
	}
	return lines, wantHunks
}

func p15DiffPairs() [][2]int {
	// Physical maximum of separated single-line hunks for 1000 rows is 500.
	return [][2]int{{1000, 0}, {1000, 500}, {100000, 0}, {100000, 1000}, {100000, 50000}}
}

func p15MeasureDiffDraw(f *host.Frame, v *DiffView, box gfx.Rect, n int) (bytesPerFrame, mallocsPerFrame float64, perFrame time.Duration) {
	for range 3 {
		v.Draw(f, 1, 0, box)
	}
	gfx.Flush()
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	start := time.Now()
	for range n {
		v.Draw(f, 1, 0, box)
	}
	elapsed := time.Since(start)
	gfx.Flush()
	runtime.ReadMemStats(&m1)
	return float64(m1.TotalAlloc-m0.TotalAlloc) / float64(n),
		float64(m1.Mallocs-m0.Mallocs) / float64(n),
		elapsed / time.Duration(n)
}

func TestP15DiffViewSteadyDrawAllocations(t *testing.T) {
	f, s := p15OffscreenDIB(t, 96, false, 640, 400)
	dibBytes := s.Width() * s.Height() * 4
	t.Logf("DIB pixels buffer: %dx%d = %d bytes (not Snapshot)", s.Width(), s.Height(), dibBytes)
	box := f.Bounds
	for _, pair := range p15DiffPairs() {
		lines, h := p15DiffLines(pair[0], pair[1])
		name := fmt.Sprintf("rows%d_hunks%d", pair[0], h)
		t.Run(name, func(t *testing.T) {
			v := &DiffView{}
			v.Reset(lines)
			b0, m0, t0 := p15MeasureDiffDraw(f, v, box, 30)
			moved := v.NextHunk()
			if moved != (h > 0) {
				t.Fatalf("NextHunk()=%v want %v", moved, h > 0)
			}
			b1, m1, t1 := p15MeasureDiffDraw(f, v, box, 30)
			t.Logf("before jump: %.0f B/frame, %.1f allocs/frame, %v/frame; after jump: %.0f B/frame, %.1f allocs/frame, %v/frame",
				b0, m0, t0, b1, m1, t1)
			// Relative gate against pre-jump steady draw on identical viewport/lines.
			if b1 > b0*1.25+2048 {
				t.Errorf("after-jump B/frame %.0f exceeds pre-jump %.0f (+25%%/2KiB slack)", b1, b0)
			}
			if m1 > m0*1.1+8 {
				t.Errorf("after-jump allocs/frame %.1f exceeds pre-jump %.1f", m1, m0)
			}
		})
	}
}

func TestP15DiffViewNavigationAllocation(t *testing.T) {
	lines, h := p15DiffLines(100000, 50000)
	v := &DiffView{}
	v.Reset(lines)
	if v.HunkCount() != h {
		t.Fatalf("HunkCount=%d want %d", v.HunkCount(), h)
	}
	v.NextHunk()
	// Warm index state before measuring repeated navigation / count calls.
	v.HunkCount()
	v.NextHunk()
	v.PrevHunk()
	countAllocs := testing.AllocsPerRun(20, func() { _ = v.HunkCount() })
	nextAllocs := testing.AllocsPerRun(20, func() { _ = v.NextHunk() })
	prevAllocs := testing.AllocsPerRun(20, func() { _ = v.PrevHunk() })
	t.Logf("allocs/op after warm: HunkCount=%.1f NextHunk=%.1f PrevHunk=%.1f", countAllocs, nextAllocs, prevAllocs)
	if countAllocs != 0 || nextAllocs != 0 || prevAllocs != 0 {
		t.Errorf("navigation/count must not allocate after warm: %.1f %.1f %.1f", countAllocs, nextAllocs, prevAllocs)
	}
}

func TestP15RowSelectionShrinkRetention(t *testing.T) {
	const n = 1_000_000
	src := &p15RowSource{}
	sel := &RowSelection{}
	tab := Table{Selection: sel, rows: map[host.WidgetID]visibleRow{}}
	for _, i := range []int{0, 1, 2, n - 1, n - 10} {
		k := uint64(i + 1)
		tab.rows[host.WidgetID(k)] = visibleRow{key: k, index: i}
	}
	baseHeap := p15HeapAlloc()
	if !tab.SelectRow(host.WidgetID(1), src, n, false, false) {
		t.Fatal("initial click failed")
	}
	start := time.Now()
	if !tab.SelectRow(host.WidgetID(n), src, n, false, true) {
		t.Fatal("shift to million row failed")
	}
	selDur := time.Since(start)
	peakHeap := p15HeapAlloc()
	peakDelta := int64(peakHeap) - int64(baseHeap)
	bigMapPtr := p15MapIdentity(sel.keys)
	t.Logf("initial 1M shift selection: %v, count=%d, HeapAlloc delta=%d bytes (map %x)", selDur, sel.Count(), peakDelta, bigMapPtr)
	if sel.Count() != n {
		t.Fatalf("million selection count=%d", sel.Count())
	}

	// Shift click row 3: big selection shrinks to {1,2,3}; big map must be freed here.
	tab.SelectRow(host.WidgetID(3), src, n, false, true)
	shrinkHeap := p15HeapAlloc()
	afterShrinkDelta := int64(shrinkHeap) - int64(baseHeap)
	shrinkMapPtr := p15MapIdentity(sel.keys)
	t.Logf("after shift-3: count=%d, HeapAlloc delta=%d bytes (peak %d), map ptr changed=%v",
		sel.Count(), afterShrinkDelta, peakDelta, shrinkMapPtr != bigMapPtr)
	if sel.Count() != 3 || !sel.Contains(1) || !sel.Contains(2) || !sel.Contains(3) {
		t.Fatalf("shift-3 keys wrong: count=%d", sel.Count())
	}
	if shrinkMapPtr == bigMapPtr {
		t.Errorf("big map backing retained on 1M->3 shift shrink")
	}
	if peakDelta > 0 && afterShrinkDelta > peakDelta/8 {
		t.Errorf("heap retained after shrink too high: %d vs peak %d", afterShrinkDelta, peakDelta)
	}

	// Plain click row 1: must stay small (and reuse the now-small map).
	tab.SelectRow(host.WidgetID(1), src, n, false, false)
	plainHeap := p15HeapAlloc()
	plainMapPtr := p15MapIdentity(sel.keys)
	t.Logf("after plain click: count=%d, HeapAlloc delta=%d bytes, tiny map reused=%v",
		sel.Count(), int64(plainHeap)-int64(baseHeap), plainMapPtr == shrinkMapPtr)
	if sel.Count() != 1 || !sel.Contains(1) {
		t.Fatal("plain click count", sel.Count())
	}
	if shrinkMapPtr != plainMapPtr {
		t.Errorf("already-small map needlessly replaced on plain click")
	}
	if peakDelta > 0 && int64(plainHeap)-int64(baseHeap) > peakDelta/8 {
		t.Errorf("heap still retained after plain click: %d", int64(plainHeap)-int64(baseHeap))
	}
}

func TestP15TableViewCapacityShrink(t *testing.T) {
	const n = 1_000_000
	src := &p15RowSource{}
	var v TableView
	v.Reset(src, n, func(i int) bool { return true }, nil)
	capFull := cap(v.indices)
	bytesFull := p15IntBytes(capFull)
	t.Logf("full filter indices: len=%d cap=%d bytes=%d", len(v.indices), capFull, bytesFull)
	if len(v.indices) != n {
		t.Fatalf("identity keep-all must populate indices: len=%d", len(v.indices))
	}

	keepCalls := 0
	v.Reset(src, n, func(i int) bool { keepCalls++; return i < 20 }, nil)
	bytes20 := p15IntBytes(cap(v.indices))
	t.Logf("1M -> 20: count=%d len=%d cap=%d bytes=%d (before bytes=%d) keepCalls=%d",
		v.Count(), len(v.indices), cap(v.indices), bytes20, bytesFull, keepCalls)
	if keepCalls != n {
		t.Fatalf("keep called %d times want %d", keepCalls, n)
	}
	if v.Count() != 20 || v.Len() != 20 {
		t.Fatalf("filter 20 counts %d %d", v.Count(), v.Len())
	}
	if cap(v.indices) > 64 {
		t.Errorf("indices capacity not shrunk after 1M->20: cap=%d bytes=%d", cap(v.indices), bytes20)
	}
	for i := 0; i < 20; i++ {
		if v.SourceIndex(i) != i || v.RowKey(i) != uint64(i+1) {
			t.Fatalf("source index %d wrong", i)
		}
	}
	// Pagination and Page(0,0) restore filtered result without rescanning.
	v.Page(15, 10)
	if v.Len() != 5 || v.SourceIndex(0) != 15 {
		t.Fatal("page slice wrong")
	}
	v.Page(0, 0)
	if v.Len() != 20 || v.SourceIndex(19) != 19 {
		t.Fatal("page restore lost filtered rows")
	}

	v.Reset(src, n, func(i int) bool { return false }, nil)
	t.Logf("1M/20 -> 0: count=%d len=%d cap=%d", v.Count(), v.Len(), cap(v.indices))
	if v.Count() != 0 || v.Len() != 0 || v.SourceIndex(0) != -1 || v.RowKey(0) != 0 || v.CellText(0, 1) != "" {
		t.Fatal("zero filter result contract broken")
	}
	if cap(v.indices) > 64 {
		t.Errorf("zero-row filter retained large indices capacity: %d", cap(v.indices))
	}

	// Restore full unfiltered identity view: indices must be nil and full set recoverable.
	beforeKeep := keepCalls
	v.Reset(src, n, nil, nil)
	v.Page(100, 7)
	if v.Len() != 7 || v.SourceIndex(0) != 100 {
		t.Fatal("identity page")
	}
	v.Page(0, 0)
	if v.indices != nil || v.Count() != n || v.Len() != n || v.SourceIndex(n-1) != n-1 || keepCalls != beforeKeep {
		t.Fatalf("identity restore failed: indices=%v count=%d len=%d", v.indices != nil, v.Count(), v.Len())
	}
}

func TestP15TreeTableReuseAndHighWater(t *testing.T) {
	// Pure high-water shrink on visible slice after collapse.
	const children = 200_000
	nodes := make([]TreeTableNode, 0, children+1)
	nodes = append(nodes, TreeTableNode{Key: 1, Depth: 0, Expanded: true, HasChild: true})
	for i := 1; i <= children; i++ {
		nodes = append(nodes, TreeTableNode{Key: uint64(i + 1), Depth: 1, HasChild: i < 10})
	}
	tt := &TreeTable{}
	if err := tt.Reset(nodes); err != nil {
		t.Fatal(err)
	}
	visCapFull := cap(tt.visible)
	t.Logf("expanded tree: count=%d visible len=%d cap=%d bytes=%d", tt.Count(), len(tt.visible), visCapFull, p15IntBytes(visCapFull))
	if !tt.Toggle(1) || tt.Count() != 1 {
		t.Fatal("collapse failed")
	}
	visCapCollapsed := cap(tt.visible)
	t.Logf("collapsed tree: count=%d visible cap=%d (was %d)", tt.Count(), visCapCollapsed, visCapFull)
	if visCapCollapsed > 16 {
		t.Errorf("visible slice retained high-water capacity after collapse: cap=%d len=%d", visCapCollapsed, len(tt.visible))
	}
	if !tt.Toggle(1) || tt.Count() != children+1 {
		t.Fatal("re-expand did not restore visible count")
	}

	// Multi-frame nodeHits reuse and stale ID cleanup on real window paint.
	tt2 := &TreeTable{}
	smallNodes := []TreeTableNode{
		{Key: 1, Depth: 0, Expanded: true, HasChild: true},
		{Key: 2, Depth: 1, HasChild: true},
		{Key: 3, Depth: 2},
		{Key: 4, Depth: 1, HasChild: true},
	}
	if err := tt2.Reset(smallNodes); err != nil {
		t.Fatal(err)
	}
	page := &p15TreePage{tt: tt2, nodes: smallNodes, cols: []Column{{Key: 11, Label: "名称", Width: 140}}}
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 420, Height: 320}, page)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() { w.Invalidate(); win32.Update(h) }
		draw()
		ptr1 := p15MapIdentity(page.tt.nodeHits)
		n1 := len(page.tt.nodeHits)
		var someToggleID host.WidgetID
		for id, key := range page.tt.nodeHits {
			if key == 4 {
				someToggleID = id
			}
		}
		if n1 == 0 || someToggleID == 0 || page.tt.Node(someToggleID) != 4 {
			return fmt.Errorf("initial nodeHits empty or missing toggle key 4")
		}
		for range 5 {
			draw()
			if page.tt.Node(someToggleID) != 4 {
				return fmt.Errorf("nodeHits lookup wrong across frames")
			}
		}
		ptr2 := p15MapIdentity(page.tt.nodeHits)
		if ptr1 != ptr2 {
			t.Errorf("nodeHits map reallocated between identical frames (%x -> %x)", ptr1, ptr2)
		}
		// Collapse node 4 (hides no toggle arrow of node 4 itself, so reset to tree without key 4).
		newNodes := []TreeTableNode{{Key: 1, Depth: 0, Expanded: true, HasChild: true}, {Key: 2, Depth: 1}}
		if err := page.tt.Reset(newNodes); err != nil {
			return err
		}
		draw()
		if got := page.tt.Node(someToggleID); got != 0 {
			t.Errorf("stale toggle ID still resolves to key %d after Reset+Draw", got)
		}
		for id, key := range page.tt.nodeHits {
			if _, ok := page.tt.index[key]; !ok || page.tt.Node(id) != key {
				return fmt.Errorf("nodeHits entry (%d,%d) inconsistent with index", id, key)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type p15TreePage struct {
	tt    *TreeTable
	nodes []TreeTableNode
	cols  []Column
}

type p15TreeText struct{}

func (p15TreeText) CellText(key, col uint64) string { return fmt.Sprintf("%d:%d", key, col) }

func (p *p15TreePage) Draw(f *host.Frame) {
	p.tt.Draw(f, f.ID(1), 1, 2, rect(f.Px(8), f.Px(8), f.Bounds.Right-f.Px(8), f.Bounds.Bottom-f.Px(8)), p.cols, p15TreeText{})
}

func (p *p15TreePage) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	if cmd == 2 {
		p.tt.Toggle(p.tt.Node(id))
	}
}
