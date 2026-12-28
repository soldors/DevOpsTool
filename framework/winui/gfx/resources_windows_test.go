package gfx

import (
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFontSetMetricsAndOwnership(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if FontQuality(0) != QualityStandard {
		t.Fatal("unexpected default quality")
	}
	if PickFamily(nil) != "Segoe UI" {
		t.Fatal("empty stack")
	}
	catalog := InstalledFamilies()
	delete(catalog, strings.ToLower(PickFamily(UIStack())))
	if len(catalog) == len(InstalledFamilies()) && len(catalog) > 0 {
		t.Fatal("shared font catalog")
	}
	dst := NewDIB(0, 240, 90)
	if dst == nil {
		t.Fatal("DIB")
	}
	defer dst.Close()
	const text = "A中文 B，XYZ"
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		for _, q := range []byte{QualitySoft, QualitySharp, QualityStandard} {
			set := NewFontSet(dpi, q)
			for role := FontRole(0); role < fontRoleCount; role++ {
				f := set.Font(role)
				if f.Primary == 0 || f != set.Font(role) {
					t.Fatalf("uncached role %d", role)
				}
				w, h := f.MeasureText(0, text)
				dw, dh := f.MeasureText(dst.DC(), text)
				if w <= 0 || h <= 0 || w != dw || h != dh {
					t.Fatalf("%d/%d/%d screen=%dx%d DIB=%dx%d", dpi, q, role, w, h, dw, dh)
				}
				if wh := f.WrappedHeight(0, text, 48); wh <= 0 || wh != f.WrappedHeight(dst.DC(), text, 48) {
					t.Fatal("inconsistent wrapped metrics")
				}
			}
			f := set.Font(FontTableMono)
			if f.Fallback == 0 || f.Fallback != set.Font(FontTable).Primary {
				t.Fatal("table fallback")
			}
			if set.Font(FontMono).Fallback != set.Font(FontBody).Primary || set.Font(FontKeycap).Fallback != set.Font(FontGroup).Primary {
				t.Fatal("CJK fallback")
			}
			if set.Font(FontBody) != set.Font(FontNav) {
				t.Fatal("different line heights allocated duplicate HFONTs")
			}
			latin := Font{Primary: f.Primary}
			chinese := Font{Primary: f.Fallback}
			a, _ := latin.MeasureText(dst.DC(), "A")
			b, _ := chinese.MeasureText(dst.DC(), "中文")
			c, _ := latin.MeasureText(dst.DC(), "B")
			if w, _ := f.MeasureText(dst.DC(), "A中文B"); w != a+b+c {
				t.Fatalf("wrong mixed run width %d", w)
			}
			set.Close()
			set.Close()
			if set.Font(FontBody).Primary != 0 {
				t.Fatal("closed set reopened")
			}
		}
	}
	for _, invalid := range []FontSpec{{SizeTenths: 125, Weight: 500}, {SizeTenths: 125, Weight: 600}, {Weight: Bold}} {
		if h := CreateFont("Segoe UI", invalid, 96, QualityStandard); h != 0 {
			ReleaseFont(h)
			t.Fatalf("accepted %+v", invalid)
		}
	}
}

func TestTextClippingAndUnicode(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	set := NewFontSet(144, QualityStandard)
	defer set.Close()
	f := set.Font(FontMono)
	s := NewDIB(0, 200, 80)
	if s == nil {
		t.Fatal("DIB")
	}
	defer s.Close()
	const text = "A🙂B中文"
	for n := int32(0); n < 90; n++ {
		prefix, w := fitRun(s.DC(), f.Primary, text, n)
		if !utf8.ValidString(prefix) || !strings.HasPrefix(text, prefix) || w > n {
			t.Fatalf("invalid prefix %q at %d", prefix, n)
		}
	}
	for _, align := range []Alignment{AlignLeft, AlignCenter, AlignRight} {
		clear(s.Pixels())
		f.DrawText(s.DC(), Rect{Left: 10, Top: 10, Right: 48, Bottom: 62}, DefaultTheme(false).Accent, "A中文 long line", align)
		Flush()
		count := 0
		for i, p := range s.Pixels() {
			if p == 0 {
				continue
			}
			x, y := i%200, i/200
			if x < 10 || x >= 48 || y < 10 || y >= 62 {
				t.Fatalf("outside clip at %d,%d", x, y)
			}
			count++
		}
		if count == 0 {
			t.Fatal("empty clipped run")
		}
	}
}

func TestIconCacheInvalidationAndFallback(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var cache IconCache
	defer cache.Close()
	var r Raster
	defer r.Close()
	target := NewDIB(0, 96, 96)
	if target == nil {
		t.Fatal("DIB")
	}
	defer target.Close()
	calls := 0
	paint := func(dc uintptr, rect Rect, color Color) { calls++; r.Glyph(dc, rect, GlyphPlus, color) }
	drawn := func(id IconID, edge int32, ink Color) {
		cache.Draw(target.DC(), Rect{Right: edge, Bottom: edge}, id, ink, paint)
	}
	theme := DefaultTheme(false)
	drawn(1, 16, theme.Accent)
	first := cache.Bitmap(1, 16, theme.Accent)
	drawn(1, 16, theme.Accent)
	if first == 0 || first != cache.Bitmap(1, 16, theme.Accent) || calls != 1 {
		t.Fatal("bitmap not reused")
	}
	drawn(2, 16, theme.Accent)
	drawn(1, 20, theme.Accent)
	drawn(1, 16, theme.Text)
	drawn(1, 72, theme.Accent)
	if cache.Len() != 4 || calls != 5 {
		t.Fatalf("keys or oversized fallback: %d, %d", cache.Len(), calls)
	}
	for i := 0; i < iconCacheLimit; i++ {
		drawn(IconID(i+10), 16, theme.Text)
	}
	if cache.Len() > iconCacheLimit || cache.Bitmap(1, 16, theme.Accent) != 0 {
		t.Fatal("cache not bounded")
	}
	cache.Close()
	cache.Close()
	if cache.Len() != 0 {
		t.Fatal("retained handles")
	}
	drawn(2, 16, theme.Text)
	if cache.Len() != 1 {
		t.Fatal("cache not reusable")
	}
}

func TestThemeAccentsAndIsolation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		base := DefaultTheme(dark)
		if base != NewTheme(dark, Indigo) || base != NewTheme(dark, Accent(255)) {
			t.Fatal("default accent")
		}
		for _, a := range []Accent{Blue, Green} {
			v := NewTheme(dark, a)
			if v.Accent == base.Accent || v.Selected != v.AccentSoft || v.PaneDividerHover != v.Accent || v.PrimaryText != v.AccentOnFill || v.CardHoverBorder != Mix(v.Accent, v.CardSurface, 0.45) || v.Layers != base.Layers || v.Layers.Text == v.Layers.Inset {
				t.Fatalf("accent %d", a)
			}
			v.Layers.Text = v.Danger
			if v.Layers == NewTheme(dark, a).Layers {
				t.Fatal("mutated global palette")
			}
		}
	}
}
