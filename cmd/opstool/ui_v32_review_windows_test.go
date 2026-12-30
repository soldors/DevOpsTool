package main

import (
	"testing"

	"github.com/soldors/winui/gfx"
)

func TestV32APIBodyEnterInsertsOneNewline(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleAPI
	d.hits.addFocus(box(0, 0, 100, 30), act("api-body", "", 0), "Request body")
	d.focusIndex = 0
	api := &d.app.api
	api.body = "first"
	previousRequest := api.reqID
	d.onKeyDown(vkReturn)
	if !d.onChar(vkReturn) {
		t.Fatal("focused request body did not consume WM_CHAR Return")
	}
	if api.body != "first\n" || api.reqID != previousRequest {
		t.Fatalf("Enter produced body %q and request ID %d", api.body, api.reqID)
	}
	d.ime.active = true
	if d.onChar(vkReturn) || api.body != "first\n" {
		t.Fatal("IME confirmation should not insert a body newline")
	}
}

func TestV32ThemeChangeRecreatesIconBitmap(t *testing.T) {
	d := makeAnchorWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	frame, _, ok := newIconBitmap(0, 48)
	if !ok {
		t.Fatal("could not allocate icon test surface")
	}
	t.Cleanup(frame.release)
	icon := box(8, 8, 24, 24)
	drawSearchGlyph(frame.dc, d.painter, icon, d.painter.col().Text)
	if d.painter.iconBitmaps.Len() != 1 {
		t.Fatal("expected a cached search icon")
	}
	d.setNativeTheme(!d.app.theme.dark)
	if d.painter.iconBitmaps.Len() != 0 {
		t.Fatal("theme change retained the old icon bitmap")
	}
	// 主题切换后离屏缓冲已释放，重新分配测试画布再绘制。
	frame.release()
	frame2, _, ok2 := newIconBitmap(0, 48)
	if !ok2 {
		t.Fatal("could not allocate icon test surface after theme change")
	}
	t.Cleanup(frame2.release)
	drawSearchGlyph(frame2.dc, d.painter, icon, d.painter.col().Text)
	if d.painter.iconBitmaps.Bitmap(shapeSearch, 24, gfx.Color(d.painter.col().Text)) == 0 {
		t.Fatal("search icon was not rebuilt using the new theme color")
	}
}
