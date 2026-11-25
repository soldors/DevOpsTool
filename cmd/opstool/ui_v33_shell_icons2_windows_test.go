package main

// ui_v33_shell_icons2_windows_test.go · v33 D33-01 图标呈现（D3626–D3630）
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v33iconWin(t *testing.T, dpi int32, dark bool) (*nativeWindow, uintptr) {
	t.Helper()
	app := newAppState()
	app.theme = newTheme(dark)
	d := &nativeWindow{app: app, dpi: dpi, painter: newNativePainter(dpi, app.theme)}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.app.currentSession().assetID = "orders-prod"
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
	d.painter.iconBitmaps = map[iconBitmapKey]paintBuffer{}
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, dc
}

// D3626: 导航六项图标缓存与视觉边界（每个模块页签均可绘制且缓存键含唯一 shape/edge/color）。
func TestV33NavIconBounds(t *testing.T) {
	d, dc := v33iconWin(t, 96, false)
	defer freeDC(0, dc)
	defer d.painter.releaseIconBitmaps()
	for _, m := range moduleOrder {
		d.app.module = m
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
		d.paintFrame(dc, d.layout.client, false)
	}
	if len(d.painter.iconBitmaps) == 0 {
		t.Fatalf("no icon cache entries after painting six modules")
	}
	edge := d.px(24)
	for k, buf := range d.painter.iconBitmaps {
		if k.edge <= 0 || k.edge > 64 {
			t.Fatalf("bad cache edge %d", k.edge)
		}
		if buf.dc == 0 || buf.bitmap == 0 {
			t.Fatalf("cache entry without handles: %+v", k)
		}
	}
	_ = edge
}

// D3627: 最大化/还原按钮图标随状态切换（缓存键随 shape 变化）。
func TestV33MaxRestoreIconSwitch(t *testing.T) {
	d, dc := v33iconWin(t, 96, false)
	defer freeDC(0, dc)
	defer d.painter.releaseIconBitmaps()
	d.maximized = false
	d.paintFrame(dc, d.layout.client, false)
	normal := len(d.painter.iconBitmaps)
	d.maximized = true
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
	d.paintFrame(dc, d.layout.client, false)
	maximized := len(d.painter.iconBitmaps)
	if maximized < normal {
		t.Fatalf("icon cache shrank after maximize: %d -> %d", normal, maximized)
	}
	shapes := map[iconShape]bool{}
	for k := range d.painter.iconBitmaps {
		shapes[k.shape] = true
	}
	if !shapes[shapeCaptionMax] && !shapes[shapeCaptionRestore] {
		t.Fatalf("neither max nor restore shape cached: %v", shapes)
	}
}

// D3628: 深浅主题下图标缓存以颜色区分（切主题后新键颜色不同）。
func TestV33ThemeIconColors(t *testing.T) {
	d, dc := v33iconWin(t, 96, false)
	defer freeDC(0, dc)
	defer d.painter.releaseIconBitmaps()
	d.paintFrame(dc, d.layout.client, false)
	light := map[uint32]bool{}
	for k := range d.painter.iconBitmaps {
		light[k.color] = true
	}
	d.setNativeTheme(true)
	if len(d.painter.iconBitmaps) != 0 {
		t.Fatalf("theme switch did not release icon cache")
	}
	d.paintFrame(dc, d.layout.client, false)
	if len(d.painter.iconBitmaps) == 0 {
		t.Fatalf("dark theme produced no icons")
	}
	// 与主题相关的图标颜色必须变化（允许少量与主题无关的固定色，如白色高亮）
	differ := 0
	for k := range d.painter.iconBitmaps {
		if !light[k.color] {
			differ++
		}
	}
	if differ == 0 {
		t.Fatalf("no dark-theme icon color differs from light set")
	}
}

// D3629: 虚拟 200%（192 DPI）下图标边界与句柄仍有效。
func TestV33Virtual200IconBounds(t *testing.T) {
	d, dc := v33iconWin(t, 192, false)
	defer freeDC(0, dc)
	defer d.painter.releaseIconBitmaps()
	d.paintFrame(dc, d.layout.client, false)
	if len(d.painter.iconBitmaps) == 0 {
		t.Fatalf("no icons at 192dpi")
	}
	for k, buf := range d.painter.iconBitmaps {
		if k.edge <= 0 || buf.width < k.edge || buf.height < k.edge {
			t.Fatalf("192dpi entry invalid key=%+v size=%dx%d", k, buf.width, buf.height)
		}
	}
	// 图标不应超出顶栏
	bar := d.layout.topBar
	for _, region := range d.hits.regions {
		if region.action.kind == "theme" || region.action.kind == "caption" {
			if region.rect.Top < bar.Top || region.rect.Bottom > bar.Bottom {
				t.Fatalf("chrome control outside topbar at 192dpi: %+v", region.rect)
			}
		}
	}
}

// D3630: 主题往返资源（多轮切换后缓存与句柄有界）。
func TestV33ThemeRoundTripResources(t *testing.T) {
	d, dc := v33iconWin(t, 96, false)
	defer freeDC(0, dc)
	defer d.painter.releaseIconBitmaps()
	base := gdiObjectCount()
	if base < 0 {
		t.Skip("gdi unavailable")
	}
	peak := base
	for i := 0; i < 6; i++ {
		d.setNativeTheme(i%2 == 1)
		d.paintFrame(dc, d.layout.client, false)
		if n := gdiObjectCount(); n > peak {
			peak = n
		}
	}
	// 结束后同状态重绘不应继续增长
	d.paintFrame(dc, d.layout.client, false)
	a := gdiObjectCount()
	d.paintFrame(dc, d.layout.client, false)
	b := gdiObjectCount()
	if b > a+2 {
		t.Fatalf("same-state repaint grows gdi: %d -> %d", a, b)
	}
	if peak-base > 60 {
		t.Fatalf("theme round trip gdi peak too high: base=%d peak=%d", base, peak)
	}
}


