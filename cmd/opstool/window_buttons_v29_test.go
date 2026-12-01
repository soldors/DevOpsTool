package main

import "testing"

func TestWindowCaptionGeometryAndHitAtRightEdge(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		d := &nativeWindow{dpi: dpi}
		client := box(0, 0, d.px(1000), d.px(720))
		bar := box(0, 0, client.Right, d.px(topBarHeight))
		_, _, captions := d.topBarControls(bar)
		minR, maxR, closeR := captions[0], captions[1], captions[2]
		if closeR.Right != client.Right || closeR.Top != 0 {
			t.Fatalf("DPI=%d 关闭按钮未贴右上角: %+v", dpi, closeR)
		}
		if closeR.Bottom != bar.Bottom-1 {
			t.Fatalf("DPI=%d 关闭按钮底边=%d want=%d", dpi, closeR.Bottom, bar.Bottom-1)
		}
		if minR.Right != maxR.Left || maxR.Right != closeR.Left {
			t.Fatalf("DPI=%d 三键存在缝隙: %+v", dpi, captions)
		}
		for _, maximized := range []bool{false, true} {
			d.maximized = maximized
			if got := d.hitTestClient(client, client.Right-1, 0); got != hitClient {
				t.Fatalf("DPI=%d maximized=%t: 右上角命中=%d want=HTCLIENT", dpi, maximized, got)
			}
			if got := d.hitTestClient(client, closeR.Left+2, 2); got != hitClient {
				t.Fatalf("DPI=%d maximized=%t: 关闭按钮命中=%d", dpi, maximized, got)
			}
		}
	}
}

func TestWindowCaptionGlyphFollowsZoomState(t *testing.T) {
	d := &nativeWindow{maximized: true}
	if !d.windowZoomed() {
		t.Fatal("无 HWND 夹具应回退到 maximized 标志")
	}
	if got := windowCaptionGlyph("max", true); got != "restore" {
		t.Fatalf("最大化图标=%q want restore", got)
	}
	if got := windowCaptionGlyph("max", false); got != "max" {
		t.Fatalf("普通图标=%q want max", got)
	}
}

func captionTestWindow(t *testing.T, dpi int32, dark bool) (*nativeWindow, layout, int32, []uint32, paintBuffer, func()) {
	t.Helper()
	d := &nativeWindow{dpi: dpi, app: newAppState()}
	d.app.theme = newTheme(dark)
	d.painter = newNativePainter(dpi, d.app.theme)
	client := box(0, 0, d.px(1000), d.px(720))
	l := d.computeLayout(client)
	edge := d.px(1000)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		d.painter.release()
		t.Skip("no memory DIB")
	}
	cleanup := func() {
		surface.release()
		d.painter.release()
	}
	d.paintHover = &d.windowHover
	return d, l, edge, pixels, surface, cleanup
}

func TestWindowCaptionHoverAndPressedPixels(t *testing.T) {
	d, l, edge, pixels, surface, cleanup := captionTestWindow(t, 96, false)
	defer cleanup()
	bar := l.topBar
	_, _, captions := d.topBarControls(bar)
	minR, closeR := captions[0], captions[2]
	pal := d.painter.col()

	// 常亮最小化图标为 text-1（#374151）。
	d.windowHover.active = false
	d.paintTopBar(surface.dc, layout{topBar: bar})
	flushIconGDI.Call()
	cy := (minR.Top + minR.Bottom) / 2
	if got := pixels[int(cy)*int(edge)+int((minR.Left+minR.Right)/2)] & 0xFFFFFF; got != captionInkLight {
		t.Fatalf("最小化常态图标=%06X want %06X", got, captionInkLight)
	}

	// 关闭悬停：红色铺满到最右侧像素，底边 1px 边框保留。
	d.windowHover.active, d.windowHover.x, d.windowHover.y = true, closeR.Right-1, closeR.Top
	d.paintTopBar(surface.dc, layout{topBar: bar})
	flushIconGDI.Call()
	if got := pixels[int(closeR.Top)*int(edge)+int(closeR.Right-1)] & 0xFFFFFF; got != 0xE81123 {
		t.Fatalf("关闭悬停最右像素=%06X want E81123", got)
	}
	if got := pixels[int(bar.Bottom-1)*int(edge)+int(closeR.Left+3)] & 0xFFFFFF; got != pal.Border {
		t.Fatalf("悬停压断标题栏底线: %06X want %06X", got, pal.Border)
	}

	// 按下态更深红。
	d.captionPressed = "close"
	d.paintTopBar(surface.dc, layout{topBar: bar})
	flushIconGDI.Call()
	if got := pixels[int(closeR.Top)*int(edge)+int(closeR.Right-1)] & 0xFFFFFF; got != 0xC50F1F {
		t.Fatalf("关闭按下像素=%06X want C50F1F", got)
	}
	d.captionPressed = ""

	// 最小化悬停：6% 黑底，滑出后立即恢复 Rail。
	d.windowHover.x, d.windowHover.y = minR.Left+2, minR.Top+2
	d.paintTopBar(surface.dc, layout{topBar: bar})
	flushIconGDI.Call()
	wantHover := blendColor(pal.Rail, rgb(0, 0, 0), 0.06)
	if got := pixels[int(minR.Top+2)*int(edge)+int(minR.Left+2)] & 0xFFFFFF; got != wantHover {
		t.Fatalf("最小化悬停=%06X want %06X", got, wantHover)
	}
	d.captionPressed = ""
	d.windowHover.active, d.windowHover.x, d.windowHover.y = false, 0, 0
	d.paintTopBar(surface.dc, layout{topBar: bar})
	flushIconGDI.Call()
	if got := pixels[int(minR.Top+2)*int(edge)+int(minR.Left+2)] & 0xFFFFFF; got != pal.Rail {
		t.Fatalf("移出后悬停残留=%06X want %06X", got, pal.Rail)
	}
}

func TestWindowCaptionDarkThemeAndPressedMinMax(t *testing.T) {
	d, l, edge, pixels, surface, cleanup := captionTestWindow(t, 96, true)
	defer cleanup()
	bar := l.topBar
	_, _, captions := d.topBarControls(bar)
	minR, maxR := captions[0], captions[1]
	pal := d.painter.col()

	d.windowHover.active = false
	d.paintTopBar(surface.dc, layout{topBar: bar})
	flushIconGDI.Call()
	cy := (minR.Top + minR.Bottom) / 2
	if got := pixels[int(cy)*int(edge)+int((minR.Left+minR.Right)/2)] & 0xFFFFFF; got != captionInkDark {
		t.Fatalf("暗色最小化常态图标=%06X want %06X", got, captionInkDark)
	}

	d.windowHover.active, d.windowHover.x, d.windowHover.y = true, minR.Left+2, minR.Top+2
	d.captionPressed = "min"
	d.paintTopBar(surface.dc, layout{topBar: bar})
	flushIconGDI.Call()
	want := blendColor(pal.Rail, rgb(0xFF, 0xFF, 0xFF), 0.13)
	if got := pixels[int(minR.Top+2)*int(edge)+int(minR.Left+2)] & 0xFFFFFF; got != want {
		t.Fatalf("暗色最小化按下=%06X want %06X", got, want)
	}

	d.captionPressed = "max"
	d.windowHover.x = maxR.Left + 2
	d.paintTopBar(surface.dc, layout{topBar: bar})
	flushIconGDI.Call()
	if got := pixels[int(maxR.Top+2)*int(edge)+int(maxR.Left+2)] & 0xFFFFFF; got != want {
		t.Fatalf("暗色最大化按下=%06X want %06X", got, want)
	}
}
