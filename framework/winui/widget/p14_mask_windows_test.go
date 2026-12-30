package widget

import (
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

func p14Frame(b *testing.B, dpi int32, dark bool) *host.Frame {
	b.Helper()
	f := &host.Frame{DPI: dpi, Theme: gfx.DefaultTheme(dark), Raster: new(gfx.Raster)}
	f.Bounds = rect(0, 0, 640, 400)
	s := gfx.NewDIB(0, 640, 400)
	if s == nil {
		b.Fatal("DIB")
	}
	f.DC = s.DC()
	f.Fonts = gfx.NewFontSet(dpi, gfx.QualityStandard)
	b.Cleanup(func() {
		f.Raster.Close()
		f.Fonts.Close()
		s.Close()
	})
	return f
}

func BenchmarkP14GaugeRing300(b *testing.B) {
	f := p14Frame(b, 96, false)
	draw := func() { GaugeRing(f, rect(0, 0, 300, 300), 0.69, "69%", "", ToneSuccess) }
	for i := 0; i < 3; i++ {
		draw()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		draw()
	}
}

func BenchmarkP14Spinner24(b *testing.B) {
	f := p14Frame(b, 96, false)
	draw := func() { Spinner(f, rect(0, 0, 24, 24), f.Theme.Accent) }
	for i := 0; i < 3; i++ {
		draw()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		draw()
	}
}

func BenchmarkP14PanelAlphaR8(b *testing.B) {
	f := p14Frame(b, 96, false)
	draw := func() { PanelAlpha(f, rect(0, 0, 240, 60), 8, f.Theme.Border, f.Theme.Accent, 140) }
	for i := 0; i < 3; i++ {
		draw()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		draw()
	}
}

func TestP14MaskReuseAllocations(t *testing.T) {
	spinner := testing.Benchmark(BenchmarkP14Spinner24)
	panel := testing.Benchmark(BenchmarkP14PanelAlphaR8)
	gauge := testing.Benchmark(BenchmarkP14GaugeRing300)
	t.Logf("post-mask-reuse bytes/frame: Spinner24=%d PanelAlphaR8=%d Gauge300=%d",
		spinner.AllocedBytesPerOp(), panel.AllocedBytesPerOp(), gauge.AllocedBytesPerOp())
	// Audit baselines on amd64: 672 / 1568 / 131336 bytes per frame.
	if spinner.AllocedBytesPerOp() >= 672 || panel.AllocedBytesPerOp() >= 1568 || gauge.AllocedBytesPerOp() >= 131336 {
		t.Fatalf("mask allocation bytes did not drop: spinner=%d panel=%d gauge=%d",
			spinner.AllocedBytesPerOp(), panel.AllocedBytesPerOp(), gauge.AllocedBytesPerOp())
	}
	if spinner.AllocsPerOp() > 1 || panel.AllocsPerOp() > 15 || gauge.AllocsPerOp() > 5 {
		t.Fatalf("mask allocation count did not drop: spinner=%d panel=%d gauge=%d",
			spinner.AllocsPerOp(), panel.AllocsPerOp(), gauge.AllocsPerOp())
	}
}
