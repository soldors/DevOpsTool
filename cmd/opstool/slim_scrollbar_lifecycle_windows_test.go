package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestSlimScrollbarsAttachResizeAndVisibility(t *testing.T) {
	d := d24EditorWindow(t)
	d.painter = newNativePainter(96, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSQL
	s := d.app.currentSession()
	if s == nil {
		t.Fatal("missing fixture session")
	}
	if err := d.ensurePane(s); err != nil {
		t.Fatal(err)
	}
	pane := d.panes[s.id]
	if pane == nil {
		t.Fatal("missing pane")
	}
	pair := d.slimBySci[pane.Hwnd()]
	if pair == nil || pair.v == nil || pair.h == nil || pair.corner == nil {
		t.Fatal("slim scrollbars not created")
	}
	inner := box(10, 20, 600, 400)
	d.resizeEditorWithBars(pane, inner)
	if got := pane.Bounds(); got.Right-got.Left != 590 || got.Bottom-got.Top != 390 {
		t.Fatalf("sci bounds=%+v", got)
	}
	var v, h, c wapi.RECT
	wapi.GetClientRect(pair.v.hwnd, &v)
	wapi.GetClientRect(pair.h.hwnd, &h)
	wapi.GetClientRect(pair.corner.hwnd, &c)
	if v.Right != 10 || h.Bottom != 10 || c.Right != 10 || c.Bottom != 10 {
		t.Fatalf("track sizes v=%+v h=%+v c=%+v", v, h, c)
	}
	// 6px 滑块落在轨道右侧、左侧留 2px 背景；轨道底色与编辑器一致。
	pair.v.pos, pair.v.maxPos, pair.v.pageSize = 50, 100, 10
	surface, pixels, ok := newIconBitmap(0, 512)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	pair.v.paint(surface.dc, 10, 390)
	bg := d.editorBgColor()
	if got := pixels[180*512+0] & 0xFFFFFF; got != bg {
		t.Fatalf("track bg=%06X want=%06X", got, bg)
	}
	if got := pixels[180*512+7] & 0xFFFFFF; got == bg {
		t.Fatalf("thumb pixel equals track bg %06X", got)
	}
	pane.Show()
	visible := func(hwnd uintptr) bool {
		return wapi.GetWindowLongPtrW(hwnd, -16)&0x10000000 != 0 // WS_VISIBLE
	}
	if !visible(pair.v.hwnd) || !visible(pair.h.hwnd) || !visible(pair.corner.hwnd) {
		t.Fatal("scrollbars not shown with pane")
	}
	pane.Hide()
	if visible(pair.v.hwnd) || visible(pair.h.hwnd) || visible(pair.corner.hwnd) {
		t.Fatal("scrollbars not hidden with pane")
	}
}
