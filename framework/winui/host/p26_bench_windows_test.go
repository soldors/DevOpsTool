package host

import (
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

type p26BenchCase struct {
	setup func(*Window, *p26View, func() gfx.Point)
	op    func(*Window, *p26View, func() gfx.Point, int)
}

func p26BenchPointFuncs(w *Window, v *p26View) (blank gfx.Point, btnA func(int32) gfx.Point, btnB, chart1, chart2 gfx.Point) {
	client := p26FullSize(w)
	blank = point(client.Left+12, client.Bottom-12)
	btnA = func(frac int32) gfx.Point {
		return point(v.btnA.Left+(v.btnA.Right-v.btnA.Left)*frac/4, (v.btnA.Top+v.btnA.Bottom)/2)
	}
	btnB = point((v.btnB.Left+v.btnB.Right)/2, (v.btnB.Top+v.btnB.Bottom)/2)
	chart1 = point(v.graph.Left+(v.graph.Right-v.graph.Left)/4, (v.graph.Top+v.graph.Bottom)/2)
	chart2 = point(v.graph.Left+(v.graph.Right-v.graph.Left)*3/4, (v.graph.Top+v.graph.Bottom)/2)
	return
}

func p26Benchmark(b *testing.B, tc p26BenchCase) {
	b.Helper()
	b.ReportAllocs()
	var snap win32.PaintMetrics
	err := Run(func(a *App) error {
		v := newP26View()
		w, err := a.Open(Options{Title: "p26-bench", Width: 720, Height: 520}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		p26Full(w)
		blank, btnA, btnB, chart1, chart2 := p26BenchPointFuncs(w, v)
		pt := func(kind int) gfx.Point {
			switch kind {
			case 0:
				return blank
			case 1:
				return btnA(2)
			case 2:
				return btnB
			case 3:
				return chart1
			case 4:
				return chart2
			default:
				return point(-12, -12)
			}
		}
		b.StopTimer()
		// Leave the pointer inside a non-interactive area so the first measured
		// hover movement is not the initial enter-client full repaint.
		p26Move(w, blank)
		win32.Update(w.hwnd)
		if tc.setup != nil {
			// Any previous benchmark state is irrelevant in a fresh window.
			tc.setup(w, v, func() gfx.Point { return pt(0) })
		}
		p26Full(w)
		win32.ResetPaintMetrics()
		b.StartTimer()
		for i := 0; i < b.N; i++ {
			tc.op(w, v, func() gfx.Point { return pt(0) }, i)
		}
		b.StopTimer()
		snap = win32.PaintMetricsSnapshot()
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
	n := float64(max(1, b.N))
	b.ReportMetric(float64(snap.Frames)/n, "frames/op")
	b.ReportMetric(float64(snap.FullPixels)/n, "full-px/op")
	b.ReportMetric(float64(snap.PaintedPixels)/n, "paint-px/op")
	b.ReportMetric(float64(snap.PresentedPixels)/n, "present-px/op")
	b.ReportMetric(float64(snap.MeasureCalls)/n, "measure-call/op")
	b.ReportMetric(float64(snap.MeasureMisses)/n, "measure-miss/op")
}

func BenchmarkP26StaticFullRedraw(b *testing.B) {
	p26Benchmark(b, p26BenchCase{
		setup: func(w *Window, v *p26View, p func() gfx.Point) { v.animate = false; p26Move(w, p()) },
		op: func(w *Window, v *p26View, _ func() gfx.Point, i int) {
			w.Invalidate()
			win32.Update(w.hwnd)
		},
	})
}

func BenchmarkP26SameButton(b *testing.B) {
	p26Benchmark(b, p26BenchCase{
		op: func(w *Window, v *p26View, _ func() gfx.Point, i int) {
			p26Move(w, point(v.btnA.Left+(v.btnA.Right-v.btnA.Left)*int32(1+(i&1)*2)/4, (v.btnA.Top+v.btnA.Bottom)/2))
			win32.Update(w.hwnd)
		},
	})
}

func BenchmarkP26CrossButton(b *testing.B) {
	p26Benchmark(b, p26BenchCase{
		op: func(w *Window, v *p26View, _ func() gfx.Point, i int) {
			if i&1 == 0 {
				p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
			} else {
				p26Move(w, point((v.btnB.Left+v.btnB.Right)/2, (v.btnB.Top+v.btnB.Bottom)/2))
			}
			win32.Update(w.hwnd)
		},
	})
}

func BenchmarkP26LeaveClient(b *testing.B) {
	p26Benchmark(b, p26BenchCase{
		setup: func(w *Window, v *p26View, _ func() gfx.Point) {
			p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
		},
		op: func(w *Window, v *p26View, _ func() gfx.Point, i int) {
			if i&1 == 0 {
				p26Move(w, point(-12, -12))
			} else {
				p26Move(w, point((v.btnA.Left+v.btnA.Right)/2, (v.btnA.Top+v.btnA.Bottom)/2))
			}
			win32.Update(w.hwnd)
		},
	})
}

func BenchmarkP26ChartHover(b *testing.B) {
	p26Benchmark(b, p26BenchCase{
		op: func(w *Window, v *p26View, _ func() gfx.Point, i int) {
			x := v.graph.Left + (v.graph.Right-v.graph.Left)/4
			if i&1 == 1 {
				x = v.graph.Left + (v.graph.Right-v.graph.Left)*3/4
			}
			p26Move(w, point(x, (v.graph.Top+v.graph.Bottom)/2))
			win32.Update(w.hwnd)
		},
	})
}

func BenchmarkP26Scroll(b *testing.B) {
	p26Benchmark(b, p26BenchCase{
		op: func(w *Window, v *p26View, blank func() gfx.Point, i int) {
			win32.Send(w.hwnd, wmWheel, uintptr(120)<<16, p26LP(blank()))
			win32.Update(w.hwnd)
		},
	})
}

func BenchmarkP26Animation(b *testing.B) {
	p26Benchmark(b, p26BenchCase{
		setup: func(w *Window, v *p26View, _ func() gfx.Point) { v.animate = true },
		op: func(w *Window, v *p26View, _ func() gfx.Point, i int) {
			w.Invalidate()
			win32.Update(w.hwnd)
		},
	})
}

func BenchmarkP26HideRestore(b *testing.B) {
	p26Benchmark(b, p26BenchCase{
		setup: func(w *Window, v *p26View, _ func() gfx.Point) { v.animate = true },
		op: func(w *Window, v *p26View, _ func() gfx.Point, i int) {
			w.Hide()
			w.reclaimAt = time.Now().Add(-time.Second)
			w.handleReclaimTimer()
			win32.Show(w.hwnd, 5)
			win32.Update(w.hwnd)
		},
	})
}
