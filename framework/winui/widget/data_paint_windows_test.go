package widget

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/uitest"
	"golang.org/x/sys/windows"
)

// An offscreen frame has no input state. Accidental hit registration here
// would fail even on the first draw.
func dataPaintFrame(t *testing.T, dpi int32, dark bool) (*host.Frame, *gfx.Surface) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	s := gfx.NewDIB(0, 320, 96)
	if s == nil {
		t.Fatal("data paint DIB")
	}
	t.Cleanup(s.Close)
	f := &host.Frame{
		DC: s.DC(), Bounds: rect(0, 0, s.Width(), s.Height()), DPI: dpi,
		Theme: gfx.DefaultTheme(dark), Fonts: gfx.NewFontSet(dpi, gfx.QualityStandard),
		Raster: &gfx.Raster{},
	}
	t.Cleanup(f.Fonts.Close)
	t.Cleanup(f.Raster.Close)
	return f, s
}

func TestDataPaintThemes(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("dpi%d/dark%t", dpi, dark), func(t *testing.T) {
				checkDataPaintTheme(t, dpi, dark)
			})
		}
	}
}

// TestDataPaintFonts checks the realized faces used by the three text roles,
// including the CJK-capable face actually selected rather than only the
// requested font stack.
func TestDataPaintFonts(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		for _, dark := range []bool{false, true} {
			f, _ := dataPaintFrame(t, dpi, dark)
			for _, role := range []gfx.FontRole{gfx.FontBodyBold, gfx.FontBody, gfx.FontTable} {
				font := f.Fonts.Font(role)
				if font.Primary == 0 {
					t.Fatalf("dpi%d dark%t role %d: zero primary font", dpi, dark, role)
				}
				spec := gfx.RoleSpec(role)
				if err := uitest.CheckFont(gfx.ActualFace(font.Primary), spec.Weight, gfx.QualityStandard); err != nil {
					t.Fatalf("dpi%d dark%t role %d: %v", dpi, dark, role, err)
				}
			}
		}
	}
}

func checkDataPaintTheme(t *testing.T, dpi int32, dark bool) {
	f, s := dataPaintFrame(t, dpi, dark)
	c, px := f.Theme, f.Px
	r := rect(10, 14, 310, 14+px(28))
	content := rect(r.Left+px(8), r.Top, r.Right-px(8), r.Bottom)
	check := func(name string, paint, reference func()) {
		t.Helper()
		f.Fill(f.Bounds, c.Danger)
		paint()
		gfx.Flush()
		got := slices.Clone(s.Pixels())
		f.Fill(f.Bounds, c.Danger)
		reference()
		gfx.Flush()
		for i, want := range s.Pixels() {
			if got[i] != want {
				t.Fatalf("%s at (%d,%d): got %x, want %x", name, i%int(s.Width()), i/int(s.Width()), got[i], want)
			}
		}
	}
	hover, focus := host.State{Hovered: true}, host.State{Hovered: true, Focused: true}
	for _, row := range []struct {
		odd, selected bool
		state         host.State
		fill          gfx.Color
	}{
		{false, false, host.State{}, c.CardSurface},
		{true, false, host.State{}, c.Stripe},
		{true, false, hover, c.Hover},
		{true, true, hover, c.AccentSoft},
		{false, false, focus, c.AccentSoft},
	} {
		check("row", func() { paintDataRow(f, r, row.odd, row.selected, row.state) }, func() { f.Fill(r, row.fill) })
	}
	for _, align := range []gfx.Alignment{gfx.AlignLeft, gfx.AlignCenter, gfx.AlignRight} {
		check("header", func() { paintDataHeader(f, r, "列名", align, host.State{}, 0) }, func() {
			f.Fill(r, c.Bar)
			f.Text(content, gfx.FontBodyBold, c.Muted, "列名", align)
		})
		for _, muted := range []bool{false, true} {
			ink := c.Text
			if muted {
				ink = c.Muted
			}
			check("cell", func() { paintDataCell(f, r, "A中文 123", align, muted) }, func() {
				f.Text(content, gfx.FontTable, ink, "A中文 123", align)
			})
		}
	}
	for _, st := range []host.State{hover, {Focused: true}} {
		check("active header", func() { paintDataHeader(f, r, "列", gfx.AlignLeft, st, 0) }, func() {
			f.Fill(r, c.Hover)
			f.Text(content, gfx.FontBodyBold, c.AccentText, "列", gfx.AlignLeft)
		})
	}
	long := strings.Repeat("多字标题", 20)
	for _, sort := range []struct {
		dir   int
		arrow string
	}{{-1, "↓"}, {1, "↑"}} {
		check("sort "+sort.arrow, func() { paintDataHeader(f, r, long, gfx.AlignLeft, host.State{}, sort.dir) }, func() {
			f.Fill(r, c.Bar)
			title := content
			w, _ := f.Fonts.Font(gfx.FontBodyBold).MeasureText(f.DC, sort.arrow)
			title.Right -= w + px(4)
			f.Text(title, gfx.FontBodyBold, c.AccentText, long, gfx.AlignLeft)
			f.Text(content, gfx.FontBodyBold, c.AccentText, sort.arrow, gfx.AlignRight)
		})
	}
	x := r.Left + px(6) + 2*px(16)
	for _, node := range []struct {
		expandable, expanded bool
		glyph                gfx.Glyph
	}{
		{},
		{true, false, gfx.GlyphChevronRight},
		{true, true, gfx.GlyphChevronDown},
	} {
		check("tree", func() { paintTreeNode(f, r, "节点", 2, node.expandable, node.expanded, false, host.State{}) }, func() {
			f.Fill(r, c.CardSurface)
			if node.expandable {
				f.Raster.Glyph(f.DC, rect(x, r.Top, x+px(18), r.Bottom), node.glyph, c.Muted)
			}
			f.Text(rect(x+px(18), r.Top, r.Right, r.Bottom), gfx.FontBody, c.Text, "节点", gfx.AlignLeft)
		})
	}
}

func TestDataPaintClipping(t *testing.T) {
	f, s := dataPaintFrame(t, 96, false)
	long := strings.Repeat("长 English ", 20)
	for _, w := range []int32{math.MinInt32, -1, 0, 1, 16, 17, 23, 24, 25, 60, 200} {
		for h := int32(-1); h <= 26; h++ {
			r := rect(20, 20, 20+w, 20+h)
			f.Fill(f.Bounds, f.Theme.Danger)
			paintDataHeader(f, r, long, gfx.AlignRight, host.State{}, 1)
			paintDataCell(f, r, long, gfx.AlignCenter, false)
			paintTreeNode(f, r, long, 0, true, false, true, host.State{})
			gfx.Flush()
			for i, p := range s.Pixels() {
				x, y := int32(i)%s.Width(), int32(i)/s.Width()
				if (x < r.Left || x >= r.Right || y < r.Top || y >= r.Bottom) && p != uint32(f.Theme.Danger) {
					t.Fatalf("paint escaped %+v at %d,%d", r, x, y)
				}
			}
		}
	}
	for _, depth := range []int{-1, 1 << 28, math.MaxInt} {
		paintTreeNode(f, f.Bounds, long, depth, true, true, true, host.State{})
		gfx.Flush()
		for _, p := range s.Pixels() {
			if p != uint32(f.Theme.AccentSoft) {
				t.Fatalf("depth %d wrapped into view", depth)
			}
		}
	}
}

func TestDataPaintRepeat(t *testing.T) {
	f, s := dataPaintFrame(t, 120, true)
	draw := func() {
		paintDataHeader(f, rect(0, 0, 320, 32), "数量", gfx.AlignRight, host.State{}, -1)
		row := rect(0, 32, 320, 64)
		paintDataRow(f, row, true, false, host.State{})
		paintDataCell(f, row, "1,234", gfx.AlignRight, false)
		paintTreeNode(f, rect(0, 64, 320, 96), "分类", 1, true, true, true, host.State{})
		gfx.Flush()
	}
	get := windows.NewLazySystemDLL("user32.dll").NewProc("GetGuiResources")
	draw()
	want := slices.Clone(s.Pixels())
	before, _, _ := get.Call(^uintptr(0), 0)
	for i := range 100 {
		draw()
		if !slices.Equal(want, s.Pixels()) {
			t.Fatalf("pixels changed at frame %d", i)
		}
	}
	after, _, _ := get.Call(^uintptr(0), 0)
	t.Logf("100 repaints: GDI %d -> %d", before, after)
	if before == 0 || after == 0 || after > before {
		t.Fatal("invalid or growing GDI count")
	}
}
