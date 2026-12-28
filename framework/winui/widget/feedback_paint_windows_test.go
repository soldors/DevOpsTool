package widget

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/uitest"
	"golang.org/x/sys/windows"
)

func feedbackFrame(t *testing.T, dpi int32, dark bool) (*host.Frame, *gfx.Surface) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	f := &host.Frame{DPI: dpi, Theme: gfx.DefaultTheme(dark), Raster: new(gfx.Raster)}
	f.Bounds = rect(f.Px(11), f.Px(38), f.Px(531), f.Px(228))
	s := gfx.NewDIB(0, f.Bounds.Right+1, f.Bounds.Bottom+1)
	if s == nil {
		t.Fatal("feedback DIB")
	}
	t.Cleanup(s.Close)
	f.DC = s.DC()
	f.Fonts = gfx.NewFontSet(dpi, gfx.QualityStandard)
	t.Cleanup(f.Fonts.Close)
	t.Cleanup(f.Raster.Close)
	return f, s
}

func TestFeedbackPaintLayout(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("dpi%d/dark%t", dpi, dark), func(t *testing.T) {
				checkFeedbackLayout(t, dpi, dark)
			})
		}
	}
}

// TestFeedbackPaintFonts verifies the realized body font for both themes and
// all supported DPI values rather than trusting only the requested font spec.
func TestFeedbackPaintFonts(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		for _, dark := range []bool{false, true} {
			f, _ := feedbackFrame(t, dpi, dark)
			font := f.Fonts.Font(gfx.FontBody)
			if font.Primary == 0 {
				t.Fatalf("dpi%d dark%t: zero FontBody primary", dpi, dark)
			}
			if err := uitest.CheckFont(gfx.ActualFace(font.Primary), gfx.RoleSpec(gfx.FontBody).Weight, gfx.QualityStandard); err != nil {
				t.Fatalf("dpi%d dark%t: %v", dpi, dark, err)
			}
		}
	}
}

func checkFeedbackLayout(t *testing.T, dpi int32, dark bool) {
	long := strings.Repeat("检测到未保存的更改", 40)
	f, s := feedbackFrame(t, dpi, dark)
	b, px, c := f.Bounds, f.Px, f.Theme
	full := rect(0, 0, s.Width(), s.Height())
	check := func(r gfx.Rect, width int32, fill gfx.Color) {
		t.Helper()
		if r.Right-r.Left != width || r.Bottom <= r.Top || r.Left <= b.Left || r.Right >= b.Right || r.Top <= b.Top || r.Bottom >= b.Bottom {
			t.Fatalf("bad feedback bounds %+v in %+v, want width %d", r, b, width)
		}
		gfx.Flush()
		pixels := s.Pixels()
		if got := gfx.Color(pixels[(r.Top+px(3))*s.Width()+(r.Left+r.Right)/2] & 0xffffff); got != fill {
			t.Fatalf("fill %x, want %x", got, fill)
		}
		ink := false
		inner := inset(r, px(8))
		for i, p := range pixels {
			x, y := int32(i)%s.Width(), int32(i)/s.Width()
			color := gfx.Color(p & 0xffffff)
			if x < r.Left || x >= r.Right || y < r.Top || y >= r.Bottom {
				if color != c.PageCanvas {
					t.Fatalf("paint outside %+v at %d,%d", r, x, y)
				}
			} else if x >= inner.Left && x < inner.Right && y >= inner.Top && y < inner.Bottom && color != fill {
				ink = true
			}
		}
		if !ink {
			t.Fatal("missing feedback text")
		}
	}
	d := px(18)
	for _, x := range []int32{b.Left, b.Right - d} {
		for _, y := range []int32{b.Top, b.Bottom - d} {
			f.Fill(full, c.PageCanvas)
			a := rect(x, y, x+d, y+d)
			r := paintTooltip(f, a, long)
			check(r, px(360), c.Raised)
			if (x == b.Left && r.Left != b.Left+px(4)) || (x != b.Left && r.Right != b.Right-px(4)) ||
				(y == b.Top && r.Top != a.Bottom+px(6)) || (y != b.Top && r.Bottom != a.Top-px(6)) {
				t.Fatalf("tooltip %+v around %+v", r, a)
			}
		}
	}
	for _, danger := range []bool{false, true} {
		f.Fill(full, c.PageCanvas)
		r := paintToast(f, long, danger)
		fill := c.AccentSoft
		if danger {
			fill = c.DangerBg
		}
		check(r, px(440), fill)
		if r.Bottom != b.Bottom-px(16) || r.Left-b.Left != (b.Right-b.Left-px(440))/2 {
			t.Fatalf("toast placement %+v", r)
		}
	}
	const short = "已保存"
	width, _ := f.Fonts.Font(gfx.FontBody).MeasureText(f.DC, short)
	f.Fill(full, c.PageCanvas)
	a := inset(b, px(75))
	r := paintTooltip(f, a, short)
	check(r, width+2*px(10), c.Raised)
	if r.Top != a.Bottom+px(6) {
		t.Fatalf("tooltip should prefer below %+v", a)
	}
	f.Fill(full, c.PageCanvas)
	check(paintToast(f, short, false), width+2*px(10), c.AccentSoft)
}

func TestFeedbackPaintEmpty(t *testing.T) {
	f, s := feedbackFrame(t, 96, false)
	b := f.Bounds
	a := rect(12, 39, 18, 45)
	empty := gfx.Rect{}
	f.Fill(b, f.Theme.PageCanvas)
	gfx.Flush()
	before := slices.Clone(s.Pixels())
	for _, text := range []string{"", " \t\r\n"} {
		if paintTooltip(f, a, text) != empty || paintToast(f, text, true) != empty {
			t.Fatal("empty message")
		}
	}
	for _, anchor := range []gfx.Rect{empty, b, rect(0, 0, 10, 10)} {
		if paintTooltip(f, anchor, "提示") != empty {
			t.Fatalf("invisible or obstructing anchor %+v", anchor)
		}
	}
	for _, bounds := range []gfx.Rect{empty, rect(b.Left, b.Top, 40, b.Bottom), rect(b.Left, b.Top, b.Right, 50)} {
		f.Bounds = bounds
		if paintTooltip(f, a, "提示") != empty || paintToast(f, "提示", false) != empty {
			t.Fatalf("insufficient space %+v", bounds)
		}
	}
	gfx.Flush()
	if !slices.Equal(before, s.Pixels()) {
		t.Fatal("empty feedback changed canvas")
	}
}

// TestFeedbackPaintNarrow sweeps client widths from zero through very narrow
// bounds; it must either return the empty rect or stay fully inside Bounds.
func TestFeedbackPaintNarrow(t *testing.T) {
	for _, dpi := range []int32{96, 192} {
		f, _ := feedbackFrame(t, dpi, false)
		for w := int32(0); w <= f.Px(64); w++ {
			f.Bounds = rect(0, 0, w, 160)
			anchor := rect(0, 0, min(w, f.Px(8)), f.Px(8))
			for _, r := range []gfx.Rect{paintTooltip(f, anchor, "极窄提示"), paintToast(f, "极窄提示", true)} {
				if r == (gfx.Rect{}) {
					continue
				}
				if r.Left < f.Bounds.Left || r.Top < f.Bounds.Top || r.Right > f.Bounds.Right || r.Bottom > f.Bounds.Bottom {
					t.Fatalf("dpi%d width%d feedback escaped %+v / %+v", dpi, w, r, f.Bounds)
				}
			}
		}
	}
}

func TestFeedbackPaintRepeat(t *testing.T) {
	f, s := feedbackFrame(t, 144, true)
	f.Bounds.Right = f.Bounds.Left + f.Px(128)
	a := rect(f.Bounds.Left, f.Bounds.Top, f.Bounds.Right, f.Bounds.Top+f.Px(18))
	long := strings.Repeat("重复绘制", 30)
	draw := func() {
		t.Helper()
		f.Fill(f.Bounds, f.Theme.PageCanvas)
		tip := paintTooltip(f, a, long)
		toast := paintToast(f, long, true)
		for _, r := range []gfx.Rect{tip, toast} {
			if r.Left != f.Bounds.Left+f.Px(4) || r.Right != f.Bounds.Right-f.Px(4) {
				t.Fatalf("narrow client %+v, feedback %+v", f.Bounds, r)
			}
		}
		gfx.Flush()
	}
	draw()
	want := slices.Clone(s.Pixels())
	resources := windows.NewLazySystemDLL("user32.dll").NewProc("GetGuiResources")
	proc := uintptr(windows.CurrentProcess())
	before, _, _ := resources.Call(proc, 0)
	for range 32 {
		draw()
		if !slices.Equal(want, s.Pixels()) {
			t.Fatal("repainting changed feedback pixels")
		}
	}
	after, _, _ := resources.Call(proc, 0)
	t.Logf("GDI after warmup %d -> %d", before, after)
	if before == 0 || after == 0 || after > before {
		t.Fatal("invalid or growing GDI handle count")
	}
}
