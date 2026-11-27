package main

// v4 主窗口 1px 外边框：颜色/单像素/最大化隐藏/命中热区/激活切换。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// TestV4OuterBorderActiveAndInactiveColors 聚焦/失焦与浅色/深色边框颜色。
func TestV4OuterBorderActiveAndInactiveColors(t *testing.T) {
	const w, h = 1200, 760
	d, _ := v33win(t)
	edge := d.px(w)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(w), Bottom: d.px(h)}
	draw := func() uint32 {
		d.layout = d.computeLayout(rect)
		d.paintFrame(surface.dc, d.layout.client, false)
		flushIconGDI.Call()
		return pixels[int(d.px(h)/2)*int(edge)+0] & 0xffffff
	}
	d.app.theme = newTheme(false)
	d.painter = newNativePainter(96, d.app.theme)
	d.active = true
	if got := draw(); got != borderLightActive {
		t.Fatalf("light active border=%06X want %06X", got, borderLightActive)
	}
	d.active = false
	if got := draw(); got != borderLightInactive {
		t.Fatalf("light inactive border=%06X want %06X", got, borderLightInactive)
	}
	d.app.theme = newTheme(true)
	d.painter = newNativePainter(96, d.app.theme)
	d.active = true
	if got := draw(); got != borderDarkActive {
		t.Fatalf("dark active border=%06X want %06X", got, borderDarkActive)
	}
	d.active = false
	if got := draw(); got != borderDarkInactive {
		t.Fatalf("dark inactive border=%06X want %06X", got, borderDarkInactive)
	}
}

// TestV4OuterBorderIsOnePhysicalPixel 96/144/192 DPI 下均只占 1 物理像素。
func TestV4OuterBorderIsOnePhysicalPixel(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d, _ := v33win(t)
		d.dpi = dpi
		d.painter = newNativePainter(dpi, d.app.theme)
		d.active = true
		const w, h = 1200, 760
		edge := d.px(w)
		surface, pixels, ok := newIconBitmap(0, edge)
		if !ok {
			t.Skip("no memory DIB")
		}
		rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(w), Bottom: d.px(h)}
		d.layout = d.computeLayout(rect)
		d.paintFrame(surface.dc, d.layout.client, false)
		flushIconGDI.Call()
		midX, midY := int(d.px(w)/2), int(d.px(h)/2)
		top0 := pixels[0*int(edge)+midX] & 0xffffff
		top1 := pixels[1*int(edge)+midX] & 0xffffff
		left0 := pixels[midY*int(edge)+0] & 0xffffff
		left1 := pixels[midY*int(edge)+1] & 0xffffff
		if top0 != borderLightActive || left0 != borderLightActive {
			t.Fatalf("dpi=%d border color top=%06X left=%06X", dpi, top0, left0)
		}
		if top1 == borderLightActive && left1 == borderLightActive {
			t.Fatalf("dpi=%d border appears thicker than 1px", dpi)
		}
		bottom := pixels[(int(d.px(h))-1)*int(edge)+midX] & 0xffffff
		right := pixels[midY*int(edge)+int(d.px(w))-1] & 0xffffff
		if bottom != borderLightActive || right != borderLightActive {
			t.Fatalf("dpi=%d bottom=%06X right=%06X", dpi, bottom, right)
		}
		surface.release()
	}
}

// TestV4OuterBorderHiddenWhenMaximized 最大化时不绘制外框。
func TestV4OuterBorderHiddenWhenMaximized(t *testing.T) {
	d, _ := v33win(t)
	d.active = true
	d.maximized = true
	const w, h = 1200, 760
	edge := d.px(w)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(w), Bottom: d.px(h)}
	d.layout = d.computeLayout(rect)
	d.paintFrame(surface.dc, d.layout.client, false)
	flushIconGDI.Call()
	midX := int(d.px(w) / 2)
	if got := pixels[0*int(edge)+midX] & 0xffffff; got == borderLightActive || got == borderLightInactive {
		t.Fatalf("maximized window still painted border %06X", got)
	}
	if d.outerInset() != 0 {
		t.Fatalf("maximized inset=%d", d.outerInset())
	}
	d.maximized = false
	if d.outerInset() != 1 {
		t.Fatalf("restored inset=%d", d.outerInset())
	}
}

// TestV4ResizeHitZonesAfterBorder 边框加入后四边/四角缩放手势仍可用。
func TestV4ResizeHitZonesAfterBorder(t *testing.T) {
	d := makeAnchorWindow()
	d.active = true
	const w, h = 1200, 760
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(w), Bottom: d.px(h)}
	cases := []struct {
		name string
		x, y int32
		want uintptr
	}{
		{"left", 1, d.px(h) / 2, 10},
		{"right", d.px(w) - 2, d.px(h) / 2, 11},
		{"top", d.px(w) / 2, 1, 12},
		{"bottom", d.px(w) / 2, d.px(h) - 2, 15},
		{"top-left", 1, 1, 13},
		{"top-right", d.px(w) - 2, 1, 14},
		{"bottom-left", 1, d.px(h) - 2, 16},
		{"bottom-right", d.px(w) - 2, d.px(h) - 2, 17},
	}
	for _, c := range cases {
		if got := d.hitTestClient(rect, c.x, c.y); got != c.want {
			t.Fatalf("%s hit=%d want=%d", c.name, got, c.want)
		}
	}
}
