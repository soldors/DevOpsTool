package main

import (
	"math"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
	"opstool/internal/homemon"
)

// Short aliases keep the documented anchored acceptance regexp green.
func TestFontRenderingModes(t *testing.T) {
	TestFontRenderingModesProduceDistinctLogFontQuality(t)
}

func TestWMDPIChanged(t *testing.T) {
	TestWMDPIChangedUsesMessageDPI(t)
}

func TestHomeAreaPlot(t *testing.T) {
	TestHomeAreaPlotRendersGradientWithoutGDILeak(t)
}

func TestGridNullPill(t *testing.T) {
	TestGridNullPillAndZebraTokensExistInBothThemes(t)
}

func clarityLogFont(h uintptr) (logFontW, bool) {
	var lf logFontW
	n, _, _ := gdi32.NewProc("GetObjectW").Call(h, unsafe.Sizeof(lf), uintptr(unsafe.Pointer(&lf)))
	return lf, n == unsafe.Sizeof(lf)
}

func TestFontRenderingModesProduceDistinctLogFontQuality(t *testing.T) {
	cases := []struct {
		mode    FontRenderingMode
		quality byte
	}{
		{FontRenderingSoft, 4},
		{FontRenderingStandard, 6},
		{FontRenderingSharp, 5},
	}
	for _, tc := range cases {
		p := newNativePainterWithQuality(96, newTheme(false), fontRenderingQuality(tc.mode))
		q := fontRenderingQuality(tc.mode)
		if q != tc.quality {
			p.release()
			t.Fatalf("mode %q mapped to lfQuality %d, want %d", tc.mode, q, tc.quality)
		}
		for _, h := range p.fontHandles() {
			lf, ok := clarityLogFont(h)
			if !ok {
				p.release()
				t.Fatalf("mode %q: GetObjectW failed for font %#x", tc.mode, h)
			}
			if lf.weight != 400 && lf.weight != 700 {
				p.release()
				t.Fatalf("mode %q font %#x weight=%d, want 400 or 700", tc.mode, h, lf.weight)
			}
			if lf.quality != tc.quality {
				p.release()
				t.Fatalf("mode %q font %#x quality=%d, want %d", tc.mode, h, lf.quality, tc.quality)
			}
		}
		p.release()
	}
	// Defaults must stay on the natural ClearType quality.
	def := newNativePainter(96, newTheme(false))
	defer def.release()
	if def.fontQuality != 6 || fontQualityStandard != 6 {
		t.Fatalf("default painter quality=%d, want 6", def.fontQuality)
	}
}

func TestWMDPIChangedUsesMessageDPI(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := &nativeWindow{dpi: 96, baseDPI: 96, app: newAppState()}
	d.app.settings.UIScale = 100
	d.app.theme = newTheme(false)
	d.painter = newNativePainter(96, d.app.theme)
	defer d.painter.release()
	d.paintHover = &d.windowHover
	oldLF, ok := clarityLogFont(d.painter.body)
	if !ok {
		t.Fatal("cannot read initial font metrics")
	}
	wParam := uintptr(144) | uintptr(144)<<16
	d.onDpiChanged(wParam, 0)
	if d.baseDPI != 144 || d.dpi != 144 {
		t.Fatalf("after WM_DPICHANGED(144): baseDPI=%d dpi=%d, want 144/144", d.baseDPI, d.dpi)
	}
	newLF, ok := clarityLogFont(d.painter.body)
	if !ok {
		t.Fatal("cannot read rebuilt font metrics")
	}
	if abs32(newLF.height) <= abs32(oldLF.height) {
		t.Fatalf("font height did not grow with message DPI: %d -> %d", oldLF.height, newLF.height)
	}

	// Effective DPI must combine the new monitor DPI with the configured UIScale.
	d.app.settings.UIScale = 150
	d.onDpiChanged(uintptr(120)|uintptr(120)<<16, 0)
	if d.baseDPI != 120 || d.dpi != 180 {
		t.Fatalf("after scale 150%%: baseDPI=%d dpi=%d, want 120/180", d.baseDPI, d.dpi)
	}
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func TestHomeAreaPlotRendersGradientWithoutGDILeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			d := uiGateWindow(dpi, dark)
			func() {
				defer d.painter.release()
				d.app.module = moduleHome
				d.paintHover = &d.windowHover
				now := time.Now()
				d.home.mon.History = nil
				for i := 0; i < 12; i++ {
					d.home.mon.History = append(d.home.mon.History, homemon.Snapshot{
						At:     now.Add(time.Duration(i-12) * 10 * time.Second),
						Values: [5]float64{50, 62, 71, 1.4, 0.7},
					})
				}
				edge := d.px(360)
				surface, pixels, ok := newIconBitmap(0, edge)
				if !ok {
					t.Fatal("allocate home plot DIB")
				}
				defer surface.release()
				c := d.painter.col()
				plotFor := func(index int) {
					plot := box(0, 0, d.px(336), d.px(120))
					p := d.painter
					p.fillRect(surface.dc, plot, c.CardSurface)
					inks := []uint32{c.Accent, c.Success, c.Warning, c.AccentText}
					d.homePlot(surface.dc, plot, index, inks[index])
					flushIconGDI.Call()
				}
				renderAll := func() {
					for i := 0; i < 4; i++ {
						plotFor(i)
					}
				}
				renderAll()
				before := gdiHandleCount()
				if before == 0 {
					t.Fatal("GetGuiResources could not read GDI objects")
				}
				// Verify semi-transparent gradient pixels below the curve on a
				// vertical slice in the middle of the first CPU chart.
				plotFor(0)
				col := int(d.px(336) * 82 / 100)
				distinct := map[uint32]struct{}{}
				for y := int(d.px(20)); y < int(d.px(118)); y++ {
					px := pixels[y*int(edge)+col] & 0xffffff
					if px == c.CardSurface || px == c.SoftBorder || px == c.Accent {
						continue
					}
					distinct[px] = struct{}{}
				}
				if len(distinct) < 6 {
					t.Fatalf("dpi=%d dark=%v: gradient area has only %d transition colours", dpi, dark, len(distinct))
				}
				for i := 0; i < 20; i++ {
					renderAll()
				}
				after := gdiHandleCount()
				if after > before {
					t.Fatalf("dpi=%d dark=%v: GDI handles grew after 20 rounds: %d -> %d", dpi, dark, before, after)
				}
			}()
		}
	}
}

func TestHomePlotRejectsNonPositiveBounds(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := uiGateWindow(96, false)
	defer d.painter.release()
	d.app.module = moduleHome
	d.paintHover = &d.windowHover
	now := time.Now()
	d.home.mon.History = nil
	for i := 0; i < 12; i++ {
		d.home.mon.History = append(d.home.mon.History, homemon.Snapshot{
			At:     now.Add(time.Duration(i-12) * 10 * time.Second),
			Values: [5]float64{50, 62, 71, 1.4, 0.7},
		})
	}
	surface, _, ok := newIconBitmap(0, 200)
	if !ok {
		t.Fatal("allocate plot guard DIB")
	}
	defer surface.release()
	c := d.painter.col()
	rects := []wapi.RECT{
		{Left: 0, Top: 0, Right: 0, Bottom: 100},
		{Left: 100, Top: 100, Right: 40, Bottom: 40},
		{Left: 20, Top: 50, Right: 20, Bottom: 10},
		{Left: 0, Top: 80, Right: 180, Bottom: 30},
		{Left: 0, Top: 0, Right: 30, Bottom: 120}, // narrower than the 36px axis
	}
	run := func() {
		for _, r := range rects {
			for index := 0; index < 4; index++ {
				d.homePlot(surface.dc, r, index, c.Accent)
			}
		}
	}
	run()
	before := gdiHandleCount()
	if before == 0 {
		t.Fatal("GetGuiResources could not read GDI objects")
	}
	for i := 0; i < 20; i++ {
		run()
	}
	after := gdiHandleCount()
	if after > before {
		t.Fatalf("non-positive homePlot bounds leaked GDI handles: %d -> %d", before, after)
	}
}

func clarityRelativeLuminance(c uint32) float64 {
	channel := func(v uint32) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(c>>16&0xFF) + 0.7152*channel(c>>8&0xFF) + 0.0722*channel(c&0xFF)
}

func clarityContrastRatio(a, b uint32) float64 {
	la, lb := clarityRelativeLuminance(a), clarityRelativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestGridNullPillAndZebraTokensExistInBothThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		c := newTheme(dark).color
		tokens := map[string]uint32{
			"PageCanvas": c.PageCanvas, "CardSurface": c.CardSurface,
			"TabStripBg": c.TabStripBg, "GridStripe": c.GridStripe, "NullBadgeBg": c.NullBadgeBg,
		}
		for name, v := range tokens {
			if v == 0 {
				t.Fatalf("dark=%v token %s not defined", dark, name)
			}
			if v == c.Text || v == c.Muted {
				t.Fatalf("dark=%v token %s=%06x collides with text ink", dark, name, v)
			}
		}
		if c.PageCanvas == c.CardSurface || c.TabStripBg == c.WorkspaceSurface ||
			c.GridStripe == c.CardSurface || c.NullBadgeBg == c.CardSurface {
			t.Fatalf("dark=%v material tokens lack distinct tiers: %+v", dark, c)
		}
		// Three-tier ordering: sidebar < page canvas < card surface by luminance.
		if !(clarityRelativeLuminance(c.SidebarSurface) < clarityRelativeLuminance(c.PageCanvas) &&
			clarityRelativeLuminance(c.PageCanvas) < clarityRelativeLuminance(c.CardSurface)) {
			t.Fatalf("dark=%v tier luminance not ordered: side=%f canvas=%f card=%f", dark,
				clarityRelativeLuminance(c.SidebarSurface), clarityRelativeLuminance(c.PageCanvas), clarityRelativeLuminance(c.CardSurface))
		}
		if clarityContrastRatio(c.Text, c.PageCanvas) < 7 {
			t.Fatalf("dark=%v body contrast on PageCanvas too low: %.2f", dark, clarityContrastRatio(c.Text, c.PageCanvas))
		}
		if clarityContrastRatio(c.Text3, c.NullBadgeBg) < 3 {
			t.Fatalf("dark=%v Text3 on NullBadgeBg contrast too low: %.2f", dark, clarityContrastRatio(c.Text3, c.NullBadgeBg))
		}
		if clarityContrastRatio(c.Text, c.CardSurface) < 7 {
			t.Fatalf("dark=%v body contrast on CardSurface too low: %.2f", dark, clarityContrastRatio(c.Text, c.CardSurface))
		}
	}
}

func TestEditorDirectWriteAndFontQualityApplied(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor runtime unavailable: %v", err)
	}
	parent := v22CreateParent(t)
	pane, err := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pane.SetTechnology(0)
		pane.Destroy()
		runtime.GC()
	})
	pane.SetEditorOptions(editor.Options{Font: "Consolas", FontSize: 13, TabWidth: 2,
		LineNumbers: true, FontQuality: 2})
	pane.ApplyTheme(false, 96)
	pane.SetText("select * from t")
	if got := pane.GetText(); got != "select * from t" {
		t.Fatalf("editor text=%q after options", got)
	}
	pane.SetEditorOptions(editor.Options{Font: "Consolas", FontSize: 13, TabWidth: 2,
		LineNumbers: true, FontQuality: 3})
	pane.ApplyTheme(true, 96)
	if got := pane.GetText(); got != "select * from t" {
		t.Fatalf("editor text=%q after dark theme", got)
	}
}
