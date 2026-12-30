package main

import (
	"runtime"
	"testing"
	"time"

	"opstool/internal/homemon"
)

// Keep the input fixed across extractions. Include the GDI flush so buffered
// work cannot escape the measured frame. Never connect to a live data source.
func BenchmarkWinUIHomeRepaint(b *testing.B) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := uiGateWindow(144, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	defer releaseSDFScratch()
	buf, _, ok := newIconBitmap(0, d.px(400))
	if !ok {
		b.Fatal("create DIB")
	}
	defer buf.release()
	end := time.Unix(1700000000, 0)
	for i := 0; i < 31; i++ {
		d.home.mon.History = append(d.home.mon.History, homemon.Snapshot{
			At: end.Add(time.Duration(i-30) * 5 * time.Second), Values: [5]float64{float64(30 + i%7*4)},
		})
	}
	plot := box(d.px(12), d.px(16), d.px(336), d.px(120))
	c := d.painter.col()
	paint := func() {
		d.painter.fillRect(buf.dc, plot, c.CardSurface)
		d.homePlot(buf.dc, plot, 0, c.Accent)
		flushIconGDI.Call()
	}
	paint()
	g, u := gdiHandleCount(), userHandleCount()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		paint()
	}
	b.StopTimer()
	b.ReportMetric(float64(gdiHandleCount()-g), "GDI_delta")
	b.ReportMetric(float64(userHandleCount()-u), "USER_delta")
}

func BenchmarkWinUIScrollDrag(b *testing.B) {
	bar := SlimScrollBarCore{Vertical: true, DPI: 144}
	bar.SetTrack(box(0, 0, 15, 900))
	bar.SetMetrics(40, 100000, 0)
	if !bar.OnMouseDown(10, 10) || !bar.Dragging {
		b.Fatal("missed thumb")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bar.OnMouseMove(10, 12+i%840)
	}
	runtime.KeepAlive(&bar)
}
