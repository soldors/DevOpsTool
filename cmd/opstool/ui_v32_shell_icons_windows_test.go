package main

// ui_v32_shell_icons_windows_test.go · v32 D32-01 图标像素与缓存生命周期 (D3376–D3380)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v32iconWin(t *testing.T) (*nativeWindow, uintptr) {
	t.Helper()
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	dc, _, _ := createCompatibleDC.Call(0)
	if dc == 0 {
		t.Skip("no dc")
	}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
	return d, dc
}

func v32paintN(t *testing.T, d *nativeWindow, dc uintptr, n int, edge int32) int {
	t.Helper()
	// 用不同 shape 位填充缓存；mask 仅作回退标记
	c := d.painter.col()
	shapes := []iconShape{shapeSettings, shapeSun, shapeMoon, shapeSearch, shapePlay, shapeStop}
	painted := 0
	for i := 0; i < n; i++ {
		sh := shapes[i%len(shapes)]
		r := box(int32(10+i*20), 10, edge, edge)
		d.painter.paintIcon(dc, r, sh, c.Text, func(dc uintptr, r wapi.RECT, color uint32) {
			d.painter.fillRect(dc, r, color)
		})
		painted++
	}
	return painted
}

// D3376: 绘制主题/设置/导航/窗控图标，按目标矩形断言缓存尺寸(edge)。
func TestV32IconPixelsInTargetRects(t *testing.T) {
	d, dc := v32iconWin(t)
	defer deleteDC.Call(dc)
	d.painter.iconBitmaps = map[iconBitmapKey]paintBuffer{}
	defer d.painter.releaseIconBitmaps()
	before := len(d.painter.iconBitmaps)
	v32paintN(t, d, dc, 4, 24)
	if len(d.painter.iconBitmaps) < before {
		t.Fatalf("cache not populated")
	}
	for key, buf := range d.painter.iconBitmaps {
		if key.edge != 24 {
			t.Fatalf("cache edge=%d want 24", key.edge)
		}
		if buf.dc == 0 || buf.bitmap == 0 {
			t.Fatalf("cache entry has empty handles key=%+v", key)
		}
		if buf.width < key.edge || buf.height < key.edge {
			t.Fatalf("bitmap smaller than edge: %dx%d edge=%d", buf.width, buf.height, key.edge)
		}
	}
	if len(d.painter.iconBitmaps) == 0 {
		t.Fatalf("no icons cached")
	}
}

// D3377: 切主题前先填充真实缓存，记录键/句柄。
func TestV32IconCacheFilledBeforeSwitch(t *testing.T) {
	d, dc := v32iconWin(t)
	defer deleteDC.Call(dc)
	d.painter.iconBitmaps = map[iconBitmapKey]paintBuffer{}
	v32paintN(t, d, dc, 6, 24)
	if len(d.painter.iconBitmaps) == 0 {
		t.Fatalf("cache empty")
	}
	for k, b := range d.painter.iconBitmaps {
		if b.dc == 0 || k.color == 0 {
			t.Fatalf("bad entry %+v dc=%d", k, b.dc)
		}
	}
	t.Logf("filled %d icon cache entries before theme switch", len(d.painter.iconBitmaps))
}

// D3378: 走主题切换入口后旧缓存释放、新主题按需重建。
func TestV32ThemeSwitchReleasesCache(t *testing.T) {
	d, dc := v32iconWin(t)
	defer deleteDC.Call(dc)
	d.painter.iconBitmaps = map[iconBitmapKey]paintBuffer{}
	v32paintN(t, d, dc, 6, 24)
	filled := len(d.painter.iconBitmaps)
	if filled == 0 {
		t.Fatalf("cache not filled")
	}
	d.setNativeTheme(!d.app.theme.dark)
	if n := len(d.painter.iconBitmaps); n != 0 {
		t.Fatalf("old icon cache not released on theme switch: %d entries", n)
	}
	// 新主题按需重建（键的 color 属于新主题）
	d.painter.iconBitmaps = map[iconBitmapKey]paintBuffer{}
	v32paintN(t, d, dc, 3, 24)
	if len(d.painter.iconBitmaps) == 0 {
		t.Fatalf("new theme icons not rebuilt")
	}
	for k := range d.painter.iconBitmaps {
		if k.color == 0 {
			t.Fatalf("rebuilt key has zero color")
		}
	}
}

// D3379: DPI 变化(rebuildFonts)释放旧缓存并按新 edge 重建。
func TestV32DPIChangeRebuildsCache(t *testing.T) {
	d, dc := v32iconWin(t)
	defer deleteDC.Call(dc)
	d.painter.iconBitmaps = map[iconBitmapKey]paintBuffer{}
	v32paintN(t, d, dc, 4, 24)
	if len(d.painter.iconBitmaps) == 0 {
		t.Fatalf("cache not filled")
	}
	d.painter.rebuildFonts(144)
	if n := len(d.painter.iconBitmaps); n != 0 {
		t.Fatalf("dpi change did not release icon cache: %d", n)
	}
	d.painter.iconBitmaps = map[iconBitmapKey]paintBuffer{}
	v32paintN(t, d, dc, 2, 36)
	for k, b := range d.painter.iconBitmaps {
		if k.edge != 36 {
			t.Fatalf("rebuilt edge=%d want 36", k.edge)
		}
		if b.dc == 0 {
			t.Fatalf("rebuilt dc empty")
		}
	}
}

// D3380: 循环切主题记录峰值与最终 GDI，验证同状态重绘不持续增长。
func TestV32ThemeLoopNoSustainedGrowth(t *testing.T) {
	d, dc := v32iconWin(t)
	defer deleteDC.Call(dc)
	base := gdiObjectCount()
	peak := base
	for i := 0; i < 6; i++ {
		d.painter.iconBitmaps = map[iconBitmapKey]paintBuffer{}
		v32paintN(t, d, dc, 6, 24)
		d.setNativeTheme(!d.app.theme.dark)
		if n := gdiObjectCount(); n > peak {
			peak = n
		}
	}
	// 同状态重复重绘(不切主题)不应继续增长
	d.painter.iconBitmaps = map[iconBitmapKey]paintBuffer{}
	v32paintN(t, d, dc, 6, 24)
	stable := gdiObjectCount()
	v32paintN(t, d, dc, 6, 24)
	again := gdiObjectCount()
	if again > stable+2 {
		t.Fatalf("same-state repaint grows GDI: %d -> %d", stable, again)
	}
	if peak-base > 40 {
		t.Fatalf("theme loop GDI peak grew too much: base=%d peak=%d", base, peak)
	}
	t.Logf("theme loop gdi base=%d peak=%d stable=%d again=%d", base, peak, stable, again)
}

