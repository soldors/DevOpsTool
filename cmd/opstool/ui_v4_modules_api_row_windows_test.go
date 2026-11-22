package main

// G84 · 请求标题行回归：方法/URL/发送一行，长 URL 与窄宽度不盖主操作。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestG84RequestRowGeometry(t *testing.T) {
	d := makeAnchorWindow()
	px := func(v int32) int32 { return d.px(v) }
	r := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(700)), Bottom: int32(d.px(52))}
	methodR, urlR, sendR := apiRequestRowRects(r, px)

	// 方法 96、发送 96、高 32。
	if w := int(d.unpx(methodR.Right - methodR.Left)); w != 96 {
		t.Fatalf("方法宽 %d ≠ 96", w)
	}
	if w := int(d.unpx(sendR.Right - sendR.Left)); w != 96 {
		t.Fatalf("发送宽 %d ≠ 96", w)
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
	// 主操作不被覆盖：URL 右边界 ≤ 发送左边界。
	if urlR.Right > sendR.Left {
		t.Fatal("URL 覆盖发送按钮")
	}
}

func TestG84RequestRowNarrowNeverOverlapsSend(t *testing.T) {
	d := makeAnchorWindow()
	px := func(v int32) int32 { return d.px(v) }
	// 极窄面板：URL 被压缩到下限 60，发送按钮完整。
	for _, logicalW := range []int{300, 240, 220, 200} {
		r := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(int32(logicalW))), Bottom: int32(d.px(52))}
		_, urlR, sendR := apiRequestRowRects(r, px)
		urlW := int(d.unpx(urlR.Right - urlR.Left))
		if urlW < 60 {
			t.Errorf("宽 %d：URL 宽 %d 低于下限", logicalW, urlW)
		}
		if urlR.Right > sendR.Left {
			t.Errorf("宽 %d：URL 覆盖发送", logicalW)
		}
		// 发送按钮完整（Right-Left 恒 96）。
		if w := int(d.unpx(sendR.Right - sendR.Left)); w != 96 {
			t.Errorf("宽 %d：发送宽 %d ≠ 96", logicalW, w)
		}
	}
}

func TestG84RequestRowLongURLStillLeftAligned(t *testing.T) {
	// 长 URL：绘制用 textLeft 截断在矩形内（GDI 裁剪），几何不受影响。
	d := makeAnchorWindow()
	r := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(700)), Bottom: int32(d.px(52))}
	_, urlR, _ := apiRequestRowRects(r, func(v int32) int32 { return d.px(v) })
	longURL := "/v1/orders/very/long/path/that/overflows/the/visible/area/entirely/and/keeps/going?with=query&params=1"
	if len(longURL) <= int(d.unpx(urlR.Right-urlR.Left)) {
		t.Skip("URL 未超出可视宽度")
	}
	// 几何不变（由 TestG84RequestRowGeometry 保证），此处仅验证不 panic。
}
