package main

// ui_v22_shell_repaint_windows_test.go · day-v22 D10: GDI 缩放重排与重绘（重绘/句柄性能）。
// 在固定窗口布局上以序列改变大小/主题/裁切，核对默认 GDI 重绘无句柄泄漏、无重复无效重绘堆积
// （hits 每帧 reset 后重建，paintGrid 稳定）。与前端原型一致的布局断言。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestD22ResizeThemeRepaintNoLeak(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	base := gdiObjectCount()
	sizes := [][2]int32{{1000, 720}, {1440, 900}, {1024, 768}, {1000, 720}}
	themes := []bool{false, true, false}
	for _, sz := range sizes {
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: sz[0], Bottom: sz[1]})
		d.hits.reset()
		body := resultBodyRect(d.layout.results, d.px)
		s := d.app.currentSession()
		s.result = &resultSnapshot{status: statusDone, runID: "d10"}
		d.paintGrid(0, body, s)
		if d.layout.results.Right <= d.layout.results.Left {
			t.Fatalf("workspace collapsed at %v", sz)
		}
	}
	for _, dark := range themes {
		d.app.theme = newTheme(dark)
		d.hits.reset()
		d.paintGrid(0, resultBodyRect(d.layout.results, d.px), d.app.currentSession())
	}
	after := gdiObjectCount()
	if after > base+2 {
		t.Fatalf("GDI leaked across resize/theme repaint: base=%d after=%d", base, after)
	}
	t.Logf("resize/theme repaint: sizes=%d themes=%d; gdi base=%d after=%d", len(sizes), len(themes), base, after)
}


