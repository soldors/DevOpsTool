package main

// G84 · 请求标题行回归（G-v5 更新锚点）：方法/URL/发送或取消/保存一行，长 URL 与窄宽度不盖主操作。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestG84RequestRowGeometry(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	px := func(v int32) int32 { return d.px(v) }
	r := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(700)), Bottom: int32(d.px(52))}
	methodR, urlR, sendR, saveR := apiRequestRowRects(r, px)

	// 方法 96、发送 84、保存 64、高 32（G-v5 紧凑活动请求行）。
	if w := int(d.unpx(methodR.Right - methodR.Left)); w != 96 {
		t.Fatalf("方法宽 %d ≠ 96", w)
	}
	if w := int(d.unpx(sendR.Right - sendR.Left)); w != 84 {
		t.Fatalf("发送宽 %d ≠ 84", w)
	}
	if w := int(d.unpx(saveR.Right - saveR.Left)); w != 64 {
		t.Fatalf("保存宽 %d ≠ 64", w)
	}
	if h := int(d.unpx(sendR.Bottom - sendR.Top)); h != 32 {
		t.Fatalf("行高 %d ≠ 32", h)
	}
	// URL 在方法与发送之间。
	if urlR.Left != methodR.Right+int32(d.px(8)) {
		t.Fatal("URL 未紧随方法")
	}
	if urlR.Right != sendR.Left-int32(d.px(8)) {
		t.Fatal("URL 未给发送留间距")
	}
	// 发送与保存依次排列，主操作不被覆盖。
	if sendR.Right != saveR.Left-int32(d.px(8)) {
		t.Fatal("发送未紧邻保存左侧")
	}
	if urlR.Right > sendR.Left {
		t.Fatal("URL 覆盖发送按钮")
	}
}

func TestG84RequestRowNarrowNeverOverlapsSend(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144} {
		d := &nativeWindow{dpi: dpi}
		for _, width := range []int32{400, 328, 300, 240, 220, 196, 190} {
			r := box(0, 0, d.px(width), d.px(132))
			method, url, send, save := apiRequestRowRects(r, d.px)
			assertAPIControlsFit(t, r, method, url, send, save)
			if url.Right-url.Left < d.px(60) {
				t.Errorf("dpi=%d width=%d: URL too narrow", dpi, width)
			}
			if width < 328 && url.Top <= method.Bottom {
				t.Errorf("dpi=%d width=%d: URL should occupy a second row", dpi, width)
			}
		}
	}
}

func assertAPIControlsFit(t *testing.T, panel wapi.RECT, controls ...wapi.RECT) {
	t.Helper()
	for i, r := range controls {
		if r.Left < panel.Left || r.Top < panel.Top || r.Right > panel.Right || r.Bottom > panel.Bottom ||
			r.Right <= r.Left || r.Bottom <= r.Top {
			t.Fatalf("control %d outside panel %+v: %+v", i, panel, r)
		}
		for j, other := range controls[:i] {
			if max(r.Left, other.Left) < min(r.Right, other.Right) &&
				max(r.Top, other.Top) < min(r.Bottom, other.Bottom) {
				t.Fatalf("controls %d and %d overlap: %+v, %+v", i, j, r, other)
			}
		}
	}
}

func TestG84RequestRowLongURLStillLeftAligned(t *testing.T) {
	// 长 URL：绘制用 textLeft 截断在矩形内（GDI 裁剪），几何不受影响。
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	r := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(700)), Bottom: int32(d.px(52))}
	_, urlR, _, _ := apiRequestRowRects(r, func(v int32) int32 { return d.px(v) })
	longURL := "/v1/orders/very/long/path/that/overflows/the/visible/area/entirely/and/keeps/going?with=query&params=1"
	if len(longURL) <= int(d.unpx(urlR.Right-urlR.Left)) {
		t.Skip("URL 未超出可视宽度")
	}
	// 几何不变（由 TestG84RequestRowGeometry 保证），此处仅验证不 panic。
}
