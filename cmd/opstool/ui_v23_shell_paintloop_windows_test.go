package main

// ui_v23_shell_paintloop_windows_test.go · day-v23 D10: 真实 GDI 绘制循环与资源（有效内存 DC）。
//
// 用 paintBuffer 在有效内存 DC/位图上重绘 + 调整大小 + 切主题 + 裁剪，核对默认 GDI 无句柄增长（回落）、
// 空白悬停不重复重绘（paintprobe 覆盖）。模型布局结果与真实 DC 分列（真实 DC 由 paintBuffer 建立）。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestD23PaintLoopRealDCHandleStable(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	base := gdiObjectCount()
	var buf paintBuffer
	sizes := [][2]int32{{1280, 800}, {1024, 680}, {1440, 900}, {1000, 720}}
	for _, sz := range sizes {
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: sz[0], Bottom: sz[1]})
		if !buf.prepare(0, sz[0], sz[1]) {
			t.Skip("memory DC unavailable in this session")
		}
		s := d.app.currentSession()
		s.result = &resultSnapshot{status: statusDone, runID: "d10"}
		d.hits.reset()
		// 真实绘制到内存 DC（有效 DC，非 0）。
		d.paintGrid(buf.dc, resultBodyRect(d.layout.results, d.px), s)
		for _, dark := range []bool{false, true} {
			d.app.theme = newTheme(dark)
			d.hits.reset()
			d.paintGrid(buf.dc, resultBodyRect(d.layout.results, d.px), s)
		}
	}
	if buf.dc != 0 {
		deleteDC.Call(buf.dc)
	}
	after := gdiObjectCount()
	if after > base+4 {
		t.Fatalf("GDI grew across real-DC paint loop: base=%d after=%d", base, after)
	}
	t.Logf("real-DC paint loop: sizes=%d x themes=2; gdi base=%d after=%d (delta=%d)", len(sizes), base, after, after-base)
}
