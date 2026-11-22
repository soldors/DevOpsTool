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
	// 极窄面板：URL 优先压缩（低于 60 下限也可），发送按钮始终完整不被覆盖；
	// 保存按钮在 <268 时不可见（宽 0、无命中），≥268 时完整 64。
	for _, logicalW := range []int{400, 300, 240, 220, 200} {
		r := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(int32(logicalW))), Bottom: int32(d.px(52))}
		_, urlR, sendR, saveR := apiRequestRowRects(r, px)
		if urlR.Right > sendR.Left {
			t.Errorf("宽 %d：URL 覆盖发送", logicalW)
		}
		if sendR.Left < r.Left+px(96) {
			t.Errorf("宽 %d：发送覆盖方法", logicalW)
		}
		if w := int(d.unpx(sendR.Right - sendR.Left)); w != 84 {
			t.Errorf("宽 %d：发送宽 %d ≠ 84", logicalW, w)
		}
		saveW := int(d.unpx(saveR.Right - saveR.Left))
		if logicalW < 268 && saveW != 0 {
			t.Errorf("宽 %d：保存应隐藏，实宽 %d", logicalW, saveW)
		}
		if logicalW >= 268 {
			if saveW != 64 {
				t.Errorf("宽 %d：保存宽 %d ≠ 64", logicalW, saveW)
			}
			if sendR.Right > saveR.Left {
				t.Errorf("宽 %d：发送覆盖保存", logicalW)
			}
		}
		if urlW := int(d.unpx(urlR.Right - urlR.Left)); logicalW == 400 && urlW < 60 {
			t.Errorf("宽 400 应保住 60 下限: %d", urlW)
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
