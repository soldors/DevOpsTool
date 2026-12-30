package main

// 悬浮弹窗真实窗口生命周期回归：创建 → 双缓冲绘制 → 悬停 → 选择 → 延后关闭。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func pumpMessages() {
	for i := 0; i < 40; i++ {
		var msg wapi.MSG
		if !wapi.PeekMessage(&msg, 0, 0, 0, 1) {
			return
		}
		wapi.TranslateMessage(&msg)
		wapi.DispatchMessage(&msg)
	}
}

func TestV10PopupLifecycle(t *testing.T) {
	d := d24EditorWindow(t)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	wapi.SetWindowPos(d.hwnd, 0, 0, 0, d.px(1200), d.px(800), 0x0002|0x0004)
	var cr wapi.RECT
	wapi.GetClientRect(d.hwnd, &cr)
	d.layout = d.computeLayout(cr)
	d.paintFrame(0, cr, false)
	for _, kind := range []string{"conn", "db", "timeout"} {
		d.openToolbarPopup(kind, d.toolbarRects[0])
		if d.toolPopup.hwnd == 0 || !d.toolPopup.open {
			t.Fatalf("%s 弹窗未创建", kind)
		}
		wapi.UpdateWindow(d.toolPopup.hwnd)
		d.toolPopup.hover = 0
		invalidatePopup(d.toolPopup.hwnd, nil)
		wapi.UpdateWindow(d.toolPopup.hwnd)
		d.toolPopupChoose(0)
		pumpMessages()
		if d.toolPopup.hwnd != 0 {
			t.Fatalf("%s 弹窗未关闭", kind)
		}
	}
}
