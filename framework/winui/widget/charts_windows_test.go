package widget

import (
	"math"
	"slices"
	"testing"

	"github.com/soldors/winui/gfx"
)

func TestBarChartAndGaugeRingThemesAndDPI(t *testing.T) {
	// The outer diameter includes the stroke and three pixels of padding.
	const limitRadius = (maxMaskSide - 8 - 3) / 2.0
	if gaugeMaskSide(limitRadius, 8) != maxMaskSide || gaugeMaskSide(limitRadius+0.5, 8) != 0 || gaugeMaskSide(32768, 8) != 0 {
		t.Fatal("gauge mask size limit")
	}
	if barFraction(120, 100) != 1 || barFraction(-5, 100) != 0 || barFraction(math.NaN(), 100) != 0 || barFraction(50, 0) != 0 {
		t.Fatal("bar fraction clamp")
	}
	items := []BarItem{{Label: "甲", Value: 30, Tone: ToneAccent}, {Label: "乙", Value: 80, Tone: ToneSuccess}, {Label: "丙", Value: 40, Tone: ToneWarning}}
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			f, s := feedbackFrame(t, dpi, dark)
			f.Fill(f.Bounds, f.Theme.PageCanvas)
			gfx.Flush()
			before := slices.Clone(s.Pixels())
			top := rect(f.Bounds.Left+f.Px(4), f.Bounds.Top+f.Px(4), f.Bounds.Right-f.Px(4), f.Bounds.Top+f.Px(94))
			bottom := rect(f.Bounds.Left+f.Px(4), f.Bounds.Top+f.Px(98), f.Bounds.Right-f.Px(4), f.Bounds.Bottom-f.Px(4))
			(&BarChart{Items: items}).Draw(f, top)
			(&BarChart{Items: items, Horizontal: true, Max: 100}).Draw(f, bottom)
			GaugeRing(f, rect(f.Bounds.Left+f.Px(210), f.Bounds.Top+f.Px(30), f.Bounds.Left+f.Px(330), f.Bounds.Top+f.Px(150)), 0.78, "78%", "CPU", ToneAccent)
			gfx.Flush()
			if slices.Equal(before, s.Pixels()) {
				t.Fatalf("dpi%d dark%v charts drew nothing", dpi, dark)
			}
		}
	}

	for _, tc := range []struct {
		name  string
		items []BarItem
		max   float64
	}{
		{"empty", nil, 0},
		{"zero", []BarItem{{Label: "零", Value: 0, Tone: ToneNeutral}}, 0},
		{"overflow", []BarItem{{Label: "大", Value: 999, Tone: ToneDanger}}, 50},
	} {
		f, _ := feedbackFrame(t, 96, false)
		(&BarChart{Items: tc.items, Max: tc.max}).Draw(f, rect(20, 20, 300, 150))
		(&BarChart{Items: tc.items, Horizontal: true, Max: tc.max}).Draw(f, rect(20, 160, 300, 240))
		GaugeRing(f, rect(320, 20, 460, 160), -1, "", "空", ToneNeutral)
		GaugeRing(f, rect(320, 20, 460, 160), 2.4, "溢", "满", ToneSuccess)
		GaugeRing(f, rect(320, 20, 460, 160), math.NaN(), "", "", ToneWarning)
		if f == nil {
			t.Fatalf("%s: missing frame", tc.name)
		}
	}

	f, s := feedbackFrame(t, 96, false)
	f.Fill(f.Bounds, f.Theme.PageCanvas)
	gfx.Flush()
	plain := slices.Clone(s.Pixels())
	hoverRect := rect(20, 20, 380, 180)
	b := &BarChart{Items: items}
	b.Draw(f, hoverRect)
	gfx.Flush()
	noHover := slices.Clone(s.Pixels())
	f.Inside = true
	f.Pointer = gfx.Point{X: hoverRect.Left + 60, Y: hoverRect.Bottom - 20}
	b.Draw(f, hoverRect)
	gfx.Flush()
	if slices.Equal(noHover, s.Pixels()) || slices.Equal(plain, s.Pixels()) {
		t.Fatal("bar hover did not change rendering")
	}

	draw := func() {
		f.Fill(f.Bounds, f.Theme.PageCanvas)
		b.Draw(f, hoverRect)
		(&BarChart{Items: items, Horizontal: true}).Draw(f, rect(20, 190, 380, 260))
		GaugeRing(f, rect(390, 20, 520, 150), 0.61, "61%", "内存", ToneWarning)
	}
	for range 3 {
		draw()
	}
	g0, u0 := scrollHandleCounts()
	for range 30 {
		draw()
	}
	g1, u1 := scrollHandleCounts()
	if g1 > g0 || u1 > u0 {
		t.Fatalf("chart handles grew GDI %d->%d USER %d->%d", g0, g1, u0, u1)
	}
}
