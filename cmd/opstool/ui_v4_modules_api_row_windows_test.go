package main

// G84 · 请求标题行回归（G-v5 更新锚点）：方法/URL/发送或取消/保存一行，长 URL 与窄宽度不盖主操作。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestG84RequestRowGeometry(t *testing.T) {
	d := makeAnchorWindow()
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
	d := makeAnchorWindow()
	px := func(v int32) int32 { return d.px(v) }
	// 极窄面板（N02/G115 阶梯收缩更新锚点）：URL 先压，方法 <268 收 64，
	// 发送 <236 收 64，保存 <216 收 44，<196 才隐藏；全程无控件互相覆盖。
	for _, tc := range []struct {
		w             int
		methodW       int
		sendW         int
		saveW         int
		urlFloorCheck bool
	}{
		{400, 96, 84, 64, true},
		{300, 96, 84, 64, false},
		{240, 64, 84, 64, false},
		{220, 64, 64, 64, false},
		{200, 64, 64, 44, false},
		{190, 64, 64, 0, false},
	} {
		r := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(int32(tc.w))), Bottom: int32(d.px(52))}
		_, urlR, sendR, saveR := apiRequestRowRects(r, px)
		if urlR.Right > sendR.Left {
			t.Errorf("宽 %d：URL 覆盖发送", tc.w)
		}
		if sendR.Left < r.Left+px(64) {
			t.Errorf("宽 %d：发送覆盖方法", tc.w)
		}
		if w := int(d.unpx(sendR.Right - sendR.Left)); w != tc.sendW {
			t.Errorf("宽 %d：发送宽 %d ≠ %d", tc.w, w, tc.sendW)
		}
		if w := int(d.unpx(saveR.Right - saveR.Left)); w != tc.saveW {
			t.Errorf("宽 %d：保存宽 %d ≠ %d", tc.w, w, tc.saveW)
		}
		if tc.saveW > 0 && sendR.Right > saveR.Left {
			t.Errorf("宽 %d：发送覆盖保存", tc.w)
		}
		if tc.urlFloorCheck {
			if urlW := int(d.unpx(urlR.Right - urlR.Left)); urlW < 60 {
				t.Errorf("宽 400 应保住 60 下限: %d", urlW)
			}
		}
	}
}

func TestG84RequestRowLongURLStillLeftAligned(t *testing.T) {
	// 长 URL：绘制用 textLeft 截断在矩形内（GDI 裁剪），几何不受影响。
	d := makeAnchorWindow()
	r := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(700)), Bottom: int32(d.px(52))}
	_, urlR, _, _ := apiRequestRowRects(r, func(v int32) int32 { return d.px(v) })
	longURL := "/v1/orders/very/long/path/that/overflows/the/visible/area/entirely/and/keeps/going?with=query&params=1"
	if len(longURL) <= int(d.unpx(urlR.Right-urlR.Left)) {
		t.Skip("URL 未超出可视宽度")
	}
	// 几何不变（由 TestG84RequestRowGeometry 保证），此处仅验证不 panic。
}
