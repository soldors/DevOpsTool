package widget

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

func BenchmarkP15DiffViewIndexBuild(b *testing.B) {
	for _, pair := range p15DiffPairs() {
		lines, h := p15DiffLines(pair[0], pair[1])
		name := fmt.Sprintf("rows%d_hunks%d", pair[0], h)
		b.Run(name+"/literal_first_count", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				v := &DiffView{Lines: lines}
				if v.HunkCount() != h {
					b.Fatalf("HunkCount=%d want %d", v.HunkCount(), h)
				}
			}
		})
		b.Run(name+"/reset_then_count", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				v := &DiffView{}
				v.Reset(lines)
				if v.HunkCount() != h {
					b.Fatalf("HunkCount=%d want %d", v.HunkCount(), h)
				}
			}
		})
	}
}

type p15BenchFrame struct {
	f      *host.Frame
	s      *gfx.Surface
	closed bool
}

func newP15BenchFrame() *p15BenchFrame {
	s := gfx.NewDIB(0, 640, 400)
	bf := &p15BenchFrame{s: s, f: &host.Frame{
		DC: s.DC(), Bounds: rect(0, 0, 640, 400), DPI: 96,
		Theme: gfx.DefaultTheme(false), Fonts: gfx.NewFontSet(96, gfx.QualityStandard),
		Raster: &gfx.Raster{},
	}}
	return bf
}

func (p *p15BenchFrame) close() {
	if p.closed {
		return
	}
	p.closed = true
	p.f.Fonts.Close()
	p.f.Raster.Close()
	p.s.Close()
	gfx.Flush()
}

func p15DrawCycleWarm() {
	bf := newP15BenchFrame()
	lines := make([]DiffLine, 400)
	for i := range lines {
		lines[i] = DiffLine{Op: DiffOp(i % 4), LeftText: "ab", RightText: "cd", LeftNo: i + 1, RightNo: i + 1}
	}
	v := &DiffView{Lines: lines, Mode: DiffUnified}
	v.Draw(bf.f, 1, 0, bf.f.Bounds)
	v.Mode = DiffSideBySide
	v.NextHunk()
	v.Draw(bf.f, 1, 0, bf.f.Bounds)
	bf.close()
}

func BenchmarkP15DiffViewDraw(b *testing.B) {
	runtime.LockOSThread()
	b.Cleanup(func() { runtime.UnlockOSThread() }) // runs last (LIFO)
	// Three full create/draw/close cycles settle per-thread GDI/font resources on this thread.
	for range 3 {
		p15DrawCycleWarm()
	}
	g0, u0 := scrollHandleCounts()
	bf := newP15BenchFrame()
	defer bf.close() // safety net; explicitly closed before handle check below
	f, box := bf.f, bf.f.Bounds
	b.Logf("offscreen DIB bytes=%d (no Snapshot)", bf.s.Width()*bf.s.Height()*4)
	for _, pair := range p15DiffPairs() {
		lines, h := p15DiffLines(pair[0], pair[1])
		name := fmt.Sprintf("rows%d_hunks%d", pair[0], h)
		b.Run(name+"/before_jump", func(b *testing.B) {
			v := &DiffView{}
			v.Reset(lines)
			for range 3 {
				v.Draw(f, 1, 0, box)
			}
			gfx.Flush()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				v.Draw(f, 1, 0, box)
			}
			b.StopTimer()
			gfx.Flush()
		})
		b.Run(name+"/after_jump", func(b *testing.B) {
			v := &DiffView{}
			v.Reset(lines)
			v.NextHunk()
			for range 3 {
				v.Draw(f, 1, 0, box)
			}
			gfx.Flush()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				v.Draw(f, 1, 0, box)
			}
			b.StopTimer()
			gfx.Flush()
		})
	}
	// Close benchmark resources on this locked thread; strict <=0 net growth is gated
	// on real host windows in TestP15WindowGDIHandles and BenchmarkP15TreeTableDraw.
	bf.close()
	g1, u1 := scrollHandleCounts()
	b.Logf("DIB benchmark GDI/USER after closing benchmark frame: GDI %d->%d, USER %d->%d", g0, g1, u0, u1)
}

func BenchmarkP15RowSelectionMillion(b *testing.B) {
	const n = 1_000_000
	src := &p15RowSource{}
	rows := map[host.WidgetID]visibleRow{}
	for _, i := range []int{0, n - 1, n - 500, n - 1500} {
		rows[host.WidgetID(i+1)] = visibleRow{key: uint64(i + 1), index: i}
	}
	b.Run("initial_shift", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			sel := &RowSelection{}
			tab := Table{Selection: sel, rows: rows}
			if !tab.SelectRow(host.WidgetID(1), src, n, false, false) ||
				!tab.SelectRow(host.WidgetID(n), src, n, false, true) || sel.Count() != n {
				b.Fatal("million selection failed")
			}
		}
	})
	b.Run("shift_adjust", func(b *testing.B) {
		sel := &RowSelection{}
		tab := Table{Selection: sel, rows: rows}
		tab.SelectRow(host.WidgetID(1), src, n, false, false)
		tab.SelectRow(host.WidgetID(n), src, n, false, true)
		ids := []host.WidgetID{host.WidgetID(n - 500 + 1), host.WidgetID(n - 1500 + 1), host.WidgetID(n)}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if !tab.SelectRow(ids[i%len(ids)], src, n, false, true) {
				b.Fatal("adjust failed")
			}
		}
	})
}

type p15TreeBenchSrc struct{}

func (p15TreeBenchSrc) CellText(key, col uint64) string { return "text" }

type p15TreeBenchPage struct {
	tt   TreeTable
	cols []Column
}

func (p *p15TreeBenchPage) Draw(f *host.Frame) {
	p.tt.Draw(f, f.ID(1), 1, 2, rect(f.Px(8), f.Px(8), f.Bounds.Right-f.Px(8), f.Bounds.Bottom-f.Px(8)), p.cols, p15TreeBenchSrc{})
}
func (*p15TreeBenchPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func BenchmarkP15TreeTableDraw(b *testing.B) {
	const total = 100_000
	nodes := make([]TreeTableNode, total)
	nodes[0] = TreeTableNode{Key: 1, Depth: 0, Expanded: true, HasChild: true}
	for i := 1; i < total; i++ {
		nodes[i] = TreeTableNode{Key: uint64(i + 1), Depth: 1}
	}
	page := &p15TreeBenchPage{cols: []Column{{Key: 1, Label: "名称", Width: 200}, {Key: 2, Label: "值", Width: 120}}}
	if err := page.tt.Reset(nodes); err != nil {
		b.Fatal(err)
	}
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 560, Height: 400}, page)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		for range 10 {
			w.Invalidate()
			win32.Update(h)
		}
		g0, u0 := scrollHandleCounts()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			w.Invalidate()
			win32.Update(h)
		}
		b.StopTimer()
		g1, u1 := scrollHandleCounts()
		b.Logf("TreeTable real-window draw handles: GDI %d->%d, USER %d->%d (no Snapshot)", g0, g1, u0, u1)
		if g1 > g0 || u1 > u0 {
			return fmt.Errorf("handles grew: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
}
