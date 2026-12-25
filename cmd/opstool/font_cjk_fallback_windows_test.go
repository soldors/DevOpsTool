package main

import (
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestMonoCJKFallbackRegistryAndRelease(t *testing.T) {
	p := newNativePainter(96, newTheme(false))
	pairs := []struct {
		name     string
		mono, ui uintptr
	}{
		{"code", p.code, p.body},
		{"tableMono", p.tableMono, p.table},
		{"codeBold", p.codeBold, p.bodyStrong},
		{"keycap", p.keycap, p.menuSection},
		{"countNum", p.countNum, p.badge},
	}
	for _, tt := range pairs {
		if monoCJKFallback(tt.mono) != tt.ui {
			t.Fatalf("%s: monoCJKFallback=%#x want UI %#x", tt.name, monoCJKFallback(tt.mono), tt.ui)
		}
	}
	p.release()
	for _, tt := range pairs {
		if got := monoCJKFallback(tt.mono); got != 0 {
			t.Fatalf("%s: fallback still registered after release: %#x", tt.name, got)
		}
	}
}

func TestMonoCJKTextWidthAdditive(t *testing.T) {
	samples := []string{
		`{"name": "张三", "dept": "急诊科"}`,
		"内存 11 MB",
		"SELECT '门诊' FROM biz_charge",
	}
	for _, dpi := range []int32{96, 144} {
		p := newNativePainter(dpi, newTheme(false))
		buf := testOffscreenSurface(t, 1200)
		for _, s := range samples {
			total := textWidth(buf.dc, p.code, s)
			if total <= 0 {
				t.Fatalf("%d DPI %q: textWidth=%d", dpi, s, total)
			}
			// Only rune boundaries are legal split points for a UTF-8 string.
			idx := []int{0}
			for i := range s {
				if i != 0 {
					idx = append(idx, i)
				}
			}
			idx = append(idx, len(s))
			for _, i := range idx {
				a := textWidth(buf.dc, p.code, s[:i])
				b := textWidth(buf.dc, p.code, s[i:])
				diff := a + b - total
				if diff < -1 || diff > 1 {
					t.Fatalf("%d DPI %q split %d: %d+%d=%d != %d (diff=%d)", dpi, s, i, a, b, a+b, total, diff)
				}
			}
		}
		// Pure ASCII must bypass the CJK run loop and equal one unregistered-font extent.
		for _, s := range []string{"SELECT * FROM orders", "http://localhost:8080/v1/users", "Cascadia Mono 123"} {
			got := textWidth(buf.dc, p.code, s)
			want, _ := textExtentChunk(buf.dc, p.code, s)
			if got != want {
				t.Fatalf("%d DPI pure ASCII path changed: got=%d want=%d (%q)", dpi, got, want, s)
			}
		}
		p.release()
	}
}

func TestMonoCJKDrawNativeTextNoCrashAndEllipsis(t *testing.T) {
	p := newNativePainter(96, newTheme(false))
	buf := testOffscreenSurface(t, 800)
	dc := buf.dc
	rect := wapi.RECT{Left: 4, Top: 4, Right: 240, Bottom: 34}
	texts := []string{"纯中文很长的错误信息需要被省略号截断继续再长一点", "SELECT '门诊' FROM biz_charge", "张三 Zhang San 的混合文本"}
	for _, s := range texts {
		drawNativeText(dc, rect, p.code, 0x112233, s, 0)
		drawNativeText(dc, rect, p.code, 0x112233, s, dtCenter)
		drawNativeText(dc, rect, p.code, 0x112233, s, dtRight)
		drawNativeText(dc, wapi.RECT{Left: 4, Top: 4, Right: 24, Bottom: 34}, p.code, 0x112233, s, 0)
		drawNativeText(dc, wapi.RECT{Left: 4, Top: 4, Right: 8, Bottom: 34}, p.code, 0x112233, s, dtCenter)
		drawNativeText(dc, wapi.RECT{Left: 4, Top: 4, Right: 4, Bottom: 34}, p.code, 0x112233, s, 0)
		p.textWrapped(dc, wapi.RECT{Left: 4, Top: 4, Right: 180, Bottom: 80}, p.code, 0x112233, s)
		if wrappedTextHeight(dc, p.code, s, 180) <= 0 {
			t.Fatalf("wrappedTextHeight=0 for %q", s)
		}
	}
	runtime.GC()
	before := gdiHandleCount()
	for i := 0; i < 200; i++ {
		drawNativeText(dc, rect, p.code, 0x112233, texts[i%len(texts)], dtCenter)
		drawNativeText(dc, wapi.RECT{Left: 4, Top: 4, Right: 24, Bottom: 34}, p.code, 0x112233, texts[i%len(texts)], 0)
		drawNativeText(dc, wapi.RECT{Left: 4, Top: 4, Right: 4, Bottom: 34}, p.code, 0x112233, texts[i%len(texts)], 0)
		p.textWrapped(dc, wapi.RECT{Left: 4, Top: 4, Right: 180, Bottom: 80}, p.code, 0x112233, texts[i%len(texts)])
	}
	runtime.GC()
	after := gdiHandleCount()
	if after > before {
		t.Fatalf("GDI handles grew after 200 mixed draws: before=%d after=%d", before, after)
	}
	if !strings.Contains(texts[1], "门诊") {
		t.Fatal("fixture sanity")
	}
	p.release()
	t.Logf("mono CJK draw GDI before=%d after=%d", before, after)
}
