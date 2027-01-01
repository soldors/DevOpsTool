package gfx

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/soldors/winui/internal/win32"
)

func p26MeasureFixture(t *testing.T) (*FontSet, *Surface) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	fs := NewFontSet(96, QualityStandard)
	s := NewDIB(0, 420, 160)
	if fs == nil || s == nil {
		if fs != nil {
			fs.Close()
		}
		if s != nil {
			s.Close()
		}
		t.Fatal("cannot create text measurement fixture")
	}
	t.Cleanup(func() {
		fs.Close()
		s.Close()
	})
	return fs, s
}

func TestP26TextMeasureRepeatedShortStrings(t *testing.T) {
	fs, s := p26MeasureFixture(t)
	font := fs.Font(FontBody)
	dc := s.DC()
	width1, height1 := font.MeasureText(dc, "WinUI Monitor 123")
	width2, height2 := font.MeasureText(dc, "中文 WinUI 暂停")
	wrapW, wrapH := font.WrappedSize(dc, "第一行混合 short text\n第二行", 170)
	if width2 <= 0 || height2 <= 0 {
		t.Fatalf("mixed CJK measure=%dx%d", width2, height2)
	}

	// A standalone font is not owned by a FontSet, so it provides an uncached
	// reference for the same face/spec and DC.
	face := PickFamily(UIStack())
	primary := CreateFont(face, RoleSpec(FontBody), 96, QualityStandard)
	if primary == 0 {
		t.Fatal("standalone font")
	}
	defer ReleaseFont(primary)
	plain := Font{Primary: primary}
	if w, h := plain.MeasureText(dc, "WinUI Monitor 123"); w != width1 || h != height1 {
		t.Fatalf("ASCII measure=%dx%d standalone=%dx%d", width1, height1, w, h)
	}
	if w, h := plain.WrappedSize(dc, "第一行混合 short text\n第二行", 170); w != wrapW || h != wrapH {
		t.Fatalf("wrapped measure=%dx%d standalone=%dx%d", wrapW, wrapH, w, h)
	}

	win32.ResetPaintMetrics()
	for range 20 {
		for _, text := range []string{"WinUI Monitor 123", "中文 WinUI 暂停"} {
			w, h := font.MeasureText(dc, text)
			if w <= 0 || h <= 0 {
				t.Fatalf("measure %q = %dx%d", text, w, h)
			}
		}
		if w, h := font.WrappedSize(dc, "第一行混合 short text\n第二行", 170); w <= 0 || h <= 0 {
			t.Fatalf("wrapped measure = %dx%d", w, h)
		}
	}
	m := win32.PaintMetricsSnapshot()
	if m.MeasureCalls != 60 {
		t.Fatalf("measurement requests=%d want 60", m.MeasureCalls)
	}
	if m.MeasureMisses > 3 {
		t.Fatalf("repeated short measurements reached GDI %d times; want at most 3 cache misses (hits=%d)", m.MeasureMisses, m.MeasureCalls-m.MeasureMisses)
	}
}

func BenchmarkP26TextMeasure(b *testing.B) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	fs := NewFontSet(96, QualityStandard)
	s := NewDIB(0, 480, 180)
	if fs == nil || s == nil {
		b.Fatal("text measurement fixture")
	}
	defer func() {
		fs.Close()
		s.Close()
	}()
	font := fs.Font(FontBody)
	dc := s.DC()
	cases := []struct {
		name string
		call func()
	}{
		{"ascii-short", func() { font.MeasureText(dc, "WinUI Monitor 123") }},
		{"cjk-mixed", func() { font.MeasureText(dc, "中文 WinUI 暂停") }},
		{"wrapped-short", func() { font.WrappedSize(dc, "第一行混合 short text\n第二行", 170) }},
		{"long-uncached", func() {
			font.MeasureText(dc, "this deliberately long measurement string exceeds the bounded cache text budget and must not be retained or pinned in the window cache 0123456789")
		}},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(bb *testing.B) {
			bb.ReportAllocs()
			bb.StopTimer()
			tc.call()
			win32.ResetPaintMetrics()
			bb.StartTimer()
			for i := 0; i < bb.N; i++ {
				tc.call()
			}
			bb.StopTimer()
			m := win32.PaintMetricsSnapshot()
			n := float64(max(1, bb.N))
			bb.ReportMetric(float64(m.MeasureCalls)/n, "call/op")
			bb.ReportMetric(float64(m.MeasureMisses)/n, "miss/op")
		})
	}
}

func TestP26TextMeasureCacheCapacityIsolationAndCleanup(t *testing.T) {
	fs, s := p26MeasureFixture(t)
	font := fs.Font(FontBody)
	dc := s.DC()
	handles := make([]uintptr, 0, len(fs.fonts))
	for _, h := range fs.fonts {
		handles = append(handles, h)
		if measureOwner(Font{Primary: h}) != fs {
			t.Fatalf("font handle %#x not routed to its owning FontSet", h)
		}
	}

	// Fill beyond capacity with unique short strings. The cache is bounded in
	// entries and never retains a string longer than the short-text budget.
	win32.ResetPaintMetrics()
	for i := 0; i < measureCacheEntries*3; i++ {
		w, _ := font.MeasureText(dc, fmt.Sprintf("item-%04d", i))
		if w <= 0 {
			t.Fatalf("measurement %d failed", i)
		}
	}
	if len(fs.measures.entries) > measureCacheEntries || len(fs.measures.order) > measureCacheEntries {
		t.Fatalf("cache grew past capacity: entries=%d order=%d limit=%d", len(fs.measures.entries), len(fs.measures.order), measureCacheEntries)
	}
	m := win32.PaintMetricsSnapshot()
	if m.MeasureCalls != int64(measureCacheEntries*3) || m.MeasureMisses != int64(measureCacheEntries*3) {
		t.Fatalf("unique inserts calls/misses=%d/%d", m.MeasureCalls, m.MeasureMisses)
	}
	for key := range fs.measures.entries {
		if len(key.text) > measureTextLimit {
			t.Fatalf("cache retained oversized text with %d bytes", len(key.text))
		}
	}

	// The most recent ring entries hit; the oldest entries were evicted.
	win32.ResetPaintMetrics()
	for i := measureCacheEntries*3 - 32; i < measureCacheEntries*3; i++ {
		_, _ = font.MeasureText(dc, fmt.Sprintf("item-%04d", i))
	}
	m = win32.PaintMetricsSnapshot()
	if m.MeasureCalls != 32 || m.MeasureMisses != 0 {
		t.Fatalf("recent ring entries calls/misses=%d/%d want 32/0", m.MeasureCalls, m.MeasureMisses)
	}
	_, _ = font.MeasureText(dc, "item-0000")
	m = win32.PaintMetricsSnapshot()
	if m.MeasureMisses != 1 {
		t.Fatalf("evicted entry did not miss: %+v", m)
	}

	// Substrings are cloned: measuring a short slice of a large line must not
	// let the cache pin the line's backing array.
	fs.measures = measureCache{}
	big := strings.Repeat("x", 4096) + "tail"
	sub := big[100:164]
	_, _ = font.MeasureText(dc, sub)
	if len(fs.measures.entries) != 1 {
		t.Fatalf("substring not cached: %d", len(fs.measures.entries))
	}
	for key := range fs.measures.entries {
		if key.text != sub {
			t.Fatalf("cached key %q != %q", key.text, sub)
		}
		if unsafe.StringData(key.text) == unsafe.StringData(big) || unsafe.StringData(key.text) == unsafe.StringData(sub) {
			t.Fatal("cached substring shares storage with the large source buffer")
		}
	}

	// Oversized text is measured normally but never cached.
	fs.measures = measureCache{}
	win32.ResetPaintMetrics()
	longText := strings.Repeat("L", measureTextLimit+1)
	_, _ = font.MeasureText(dc, longText)
	_, _ = font.MeasureText(dc, longText)
	m = win32.PaintMetricsSnapshot()
	if len(fs.measures.entries) != 0 || m.MeasureCalls != 2 || m.MeasureMisses != 2 {
		t.Fatalf("oversized text was cached or skipped: entries=%d metrics=%+v", len(fs.measures.entries), m)
	}

	// Two windows' FontSets keep separate caches. The same short label misses
	// once in each window, then hits in each independently.
	fs2, s2 := p26MeasureFixture(t)
	font2 := fs2.Font(FontBody)
	fs2Handles := make([]uintptr, 0, len(fs2.fonts))
	for _, h := range fs2.fonts {
		fs2Handles = append(fs2Handles, h)
	}
	fs.measures = measureCache{}
	win32.ResetPaintMetrics()
	_, _ = font.MeasureText(dc, "共享标签")
	_, _ = font2.MeasureText(s2.DC(), "共享标签")
	_, _ = font.MeasureText(dc, "共享标签")
	_, _ = font2.MeasureText(s2.DC(), "共享标签")
	m = win32.PaintMetricsSnapshot()
	if m.MeasureCalls != 4 || m.MeasureMisses != 2 {
		t.Fatalf("dual-window cache isolation calls/misses=%d/%d want 4/2", m.MeasureCalls, m.MeasureMisses)
	}
	if measureOwner(font) != fs || measureOwner(font2) != fs2 || fs.measures.entries == nil || fs2.measures.entries == nil {
		t.Fatal("FontSet ownership or per-window cache missing")
	}

	// Close releases both the cache and the handle->owner routing.
	fs2.Close()
	for _, h := range fs2Handles {
		if measureOwner(Font{Primary: h}) != nil {
			t.Fatalf("closed FontSet handle %#x still routes to an owner", h)
		}
	}
	if len(fs2.measures.entries) != 0 || fs2.measures.order != nil {
		t.Fatal("closed FontSet retained measurement cache")
	}
	// The independent first window still routes its own handles.
	for _, h := range handles {
		if measureOwner(Font{Primary: h}) != fs {
			t.Fatalf("original handle %#x lost owner routing", h)
		}
	}
}

func TestP26TextMeasureKeysLayoutAndFallback(t *testing.T) {
	fs, s := p26MeasureFixture(t)
	font := fs.Font(FontBody)
	dc := s.DC()

	// Only the first call reaches GDI; repeated wrapped sizes reuse the entry
	// keyed by the exact width constraint.
	text := "宽度约束会改变折行与高度 measurement"
	win32.ResetPaintMetrics()
	w1, h1 := font.WrappedSize(dc, text, 140)
	w1again, h1again := font.WrappedSize(dc, text, 140)
	w2, h2 := font.WrappedSize(dc, text, 220)
	m := win32.PaintMetricsSnapshot()
	if w1 != w1again || h1 != h1again || w1 <= 0 || h1 <= 0 || w2 <= 0 || h2 <= 0 {
		t.Fatalf("wrapped cache mismatch: %dx%d/%dx%d, %dx%d", w1, h1, w1again, h1again, w2, h2)
	}
	if m.MeasureCalls != 3 || m.MeasureMisses != 2 {
		t.Fatalf("wrapped width constraint key calls/misses=%d/%d want 3/2", m.MeasureCalls, m.MeasureMisses)
	}
	if h1 == h2 && w1 == w2 {
		t.Logf("wrapped widths happened to match at 140/220: %dx%d", w1, h1)
	}

	// Mixed CJK mono text uses the fallback font; cache key includes both
	// concrete handles and the full text. The measured result must equal an
	// uncached standalone pair with the same faces.
	mono := fs.Font(FontMono)
	mw, mh := mono.MeasureText(dc, "线程 WinUI 123")
	primary := CreateFont(PickFamily(MonoStack()), RoleSpec(FontMono), 96, QualityStandard)
	fallback := CreateFont(PickFamily(UIStack()), RoleSpec(FontMono), 96, QualityStandard)
	if primary == 0 || fallback == 0 {
		t.Fatal("standalone mono/fallback fonts")
	}
	defer ReleaseFont(primary)
	defer ReleaseFont(fallback)
	plain := Font{Primary: primary, Fallback: fallback}
	pw, ph := plain.MeasureText(dc, "线程 WinUI 123")
	if mw != pw || mh != ph {
		t.Fatalf("fallback cached measure=%dx%d standalone=%dx%d", mw, mh, pw, ph)
	}

	// DPI is part of the window/FontSet identity: a 144 DPI window measures
	// larger text than the 96 DPI fixture and owns a separate cache.
	fsHi := NewFontSet(144, QualityStandard)
	if fsHi == nil {
		t.Fatal("high DPI FontSet")
	}
	defer fsHi.Close()
	hiW, hiH := fsHi.Font(FontBody).MeasureText(dc, "DPI measure")
	loW, loH := font.MeasureText(dc, "DPI measure")
	if hiW <= loW || hiH <= loH {
		t.Fatalf("DPI key did not affect metrics: 96=%dx%d 144=%dx%d", loW, loH, hiW, hiH)
	}
}
