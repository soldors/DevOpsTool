package main

// N02 · G111–G140 夜间回归（headless paint 命中测试：paintHover + 空 DC）。
//
// 用空 DC 触发真实 paint 路径以登记 hits，再断言几何、命中与焦点；
// GDI 调用在空 DC 上安全返回，不依赖交互桌面。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// nightPaintWindow 准备可 headless paint 的窗口（悬停态就绪）。
func nightPaintWindow() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	return d
}

// nightHits 收集 paint 后命中动作的种类与焦点标签。
func nightHits(d *nativeWindow) map[string][]string {
	out := map[string][]string{}
	for _, h := range d.hits.regions {
		out[h.action.kind] = append(out[h.action.kind], h.label)
	}
	return out
}

// TestN02G114RequestRowOrderAndFocus：方法/URL/发送/保存顺序、窄宽无覆盖、焦点登记。
func TestN02G114RequestRowOrderAndFocus(t *testing.T) {
	d := nightPaintWindow()
	d.app.module = moduleAPI
	for _, w := range []int{1440, 800, 300, 240, 220, 200} {
		d.hits.reset()
		panel := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(int32(w))), Bottom: int32(d.px(620))}
		d.paintAPIRequest(0, panel)
		hits := nightHits(d)
		if len(hits["api-method"]) != 1 {
			t.Fatalf("宽 %d：方法命中 %d ≠ 1", w, len(hits["api-method"]))
		}
		if len(hits["api-send"]) != 1 {
			t.Fatalf("宽 %d：发送命中 %d ≠ 1", w, len(hits["api-send"]))
		}
		if w >= 196 && len(hits["api-req-save"]) != 1 {
			t.Fatalf("宽 %d：保存命中 %d ≠ 1（≥196 应可达）", w, len(hits["api-req-save"]))
		}
		if w < 196 && len(hits["api-req-save"]) != 0 {
			t.Fatalf("宽 %d：保存应在 <196 隐藏", w)
		}
		methodR, urlR, sendR, saveR := apiRequestRowRects(panel, d.px)
		if urlR.Right > sendR.Left || sendR.Left < methodR.Right {
			t.Fatalf("宽 %d：请求行控件覆盖", w)
		}
		if saveR.Right > saveR.Left && sendR.Right > saveR.Left {
			t.Fatalf("宽 %d：发送覆盖保存", w)
		}
	}
}

// TestN02G114URLZeroWidthDropped：URL 压缩为 0 宽时不登记命中。
func TestN02G114URLZeroWidthDropped(t *testing.T) {
	d := nightPaintWindow()
	d.app.module = moduleAPI
	// 196 宽：方法 64 + 发送 64 + 保存 44 + 间隙 24 → URL 0 宽。
	panel := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(196)), Bottom: int32(d.px(620))}
	_, urlR, _, _ := apiRequestRowRects(panel, d.px)
	if urlR.Right > urlR.Left {
		t.Skip("URL 未压缩到 0")
	}
	d.hits.reset()
	d.paintAPIRequest(0, panel)
	if hits := nightHits(d); len(hits["api-url"]) != 0 {
		t.Fatalf("零宽 URL 仍登记命中 %d", len(hits["api-url"]))
	}
}

// TestN02G115SaveAvailabilityGate：保存只在可用时可达；pending 时发送变取消。
func TestN02G115SaveAvailabilityGate(t *testing.T) {
	d := nightPaintWindow()
	d.app.module = moduleAPI
	panel := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(800)), Bottom: int32(d.px(620))}

	// 模式门禁：unavailable 时发送与保存均无命中。
	d.app.api.unavailable = "演示模式"
	d.hits.reset()
	d.paintAPIRequest(0, panel)
	if hits := nightHits(d); len(hits["api-send"]) != 0 || len(hits["api-req-save"]) != 0 {
		t.Fatal("unavailable 时发送/保存不应登记命中")
	}

	// 恢复可用：两者重新登记。
	d.app.api.unavailable = ""
	d.hits.reset()
	d.paintAPIRequest(0, panel)
	if hits := nightHits(d); len(hits["api-send"]) != 1 || len(hits["api-req-save"]) != 1 {
		t.Fatalf("恢复后发送=%d 保存=%d，应各 1", len(hits["api-send"]), len(hits["api-req-save"]))
	}

	// pending：发送位置切换为取消（发送或取消单入口），保存保持可达。
	d.app.api.pending = true
	d.hits.reset()
	d.paintAPIRequest(0, panel)
	hits := nightHits(d)
	if len(hits["api-send"]) != 0 || len(hits["api-cancel"]) != 1 {
		t.Fatalf("pending 时发送=%d 取消=%d，应 0/1", len(hits["api-send"]), len(hits["api-cancel"]))
	}
	if len(hits["api-req-save"]) != 1 {
		t.Fatal("pending 时保存应保持可达")
	}
	d.app.api.pending = false
}

// TestN02G115SaveFocusLabel：保存/取消焦点标签与动作语义一致。
func TestN02G115SaveFocusLabel(t *testing.T) {
	d := nightPaintWindow()
	d.app.module = moduleAPI
	panel := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(800)), Bottom: int32(d.px(620))}
	d.hits.reset()
	d.paintAPIRequest(0, panel)
	if hits := nightHits(d); hits["api-req-save"][0] != "保存请求" || hits["api-send"][0] != "发送请求" {
		t.Fatalf("焦点标签不符：保存=%q 发送=%q", hits["api-req-save"][0], hits["api-send"][0])
	}
}
