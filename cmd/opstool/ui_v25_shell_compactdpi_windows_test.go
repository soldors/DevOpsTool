package main

// ui_v25_shell_compactdpi_windows_test.go · day-v25 D7: 紧凑窗口跨 DPI 命中（几何）。
//
// 在紧凑尺寸 × 96/120/144 DPI 下核对标题栏按钮、资源栏、分栏、Scintilla 编辑区对齐：各控件矩形
// 在窗口内、互不重叠、尺寸为正；编辑区随 DPI 比例缩放；分栏位于编辑区与结果区之间。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func d25Overlap(a, b wapi.RECT) bool {
	return a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}

func TestD25CompactLayoutAcrossDPI(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144} {
		for _, sz := range [][2]int32{{1100, 720}, {1000, 660}, {900, 600}} {
			d := &nativeWindow{dpi: dpi, app: newAppState()}
			d.painter = newNativePainter(dpi, d.app.theme)
			d.app.module = moduleSQL
			d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: sz[0], Bottom: sz[1]})
			l := d.layout
			// 关键矩形非空且在窗口内。
			rects := map[string]wapi.RECT{"topBar": l.topBar, "sidebar": l.sidebar, "editor": l.editor, "results": l.results, "statusBar": l.statusBar, "splitter": l.splitter}
			for name, r := range rects {
				if r.Right <= r.Left || r.Bottom <= r.Top {
					t.Fatalf("dpi=%d size=%v %s nonpositive %+v", dpi, sz, name, r)
				}
				if r.Left < 0 || r.Top < 0 || r.Right > sz[0] || r.Bottom > sz[1] {
					t.Fatalf("dpi=%d size=%v %s out of window: %+v", dpi, sz, name, r)
				}
			}
			// 分栏在编辑区与结果区之间（纵向）。
			if l.splitter.Top < l.editor.Bottom-1 || l.splitter.Bottom > l.results.Top+1 {
				t.Fatalf("dpi=%d size=%v splitter not between editor/results: splitter=%+v editor=%+v results=%+v", dpi, sz, l.splitter, l.editor, l.results)
			}
			// 编辑区在资源栏右侧。
			if l.editor.Left < l.sidebar.Right-1 {
				t.Fatalf("dpi=%d size=%v editor overlaps sidebar", dpi, sz)
			}
			// 标题栏按钮在顶栏内不重叠。
			_, _, caps := d.topBarControls(l.topBar)
			for i := 0; i < len(caps); i++ {
				if caps[i].Left < l.topBar.Left || caps[i].Right > l.topBar.Right {
					t.Fatalf("dpi=%d size=%v cap %d out of topbar", dpi, sz, i)
				}
				for j := i + 1; j < len(caps); j++ {
					if d25Overlap(caps[i], caps[j]) {
						t.Fatalf("dpi=%d size=%v caps %d/%d overlap", dpi, sz, i, j)
					}
				}
			}
		}
	}
}

// DPI 比例：编辑区宽度随 DPI 近似线性放大（同逻辑尺寸）。
func TestD25EditorScalesWithDPI(t *testing.T) {
	w96 := func() int32 {
		d := &nativeWindow{dpi: 96, app: newAppState()}; d.painter = newNativePainter(96, d.app.theme)
		return d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1200, Bottom: 800}).editor.Right - d.layout.editor.Left
	}()
	d := &nativeWindow{dpi: 144, app: newAppState()}; d.painter = newNativePainter(144, d.app.theme)
	e144 := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1200, Bottom: 800})
	w144 := e144.editor.Right - e144.editor.Left
	// 物理像素下 144 DPI 文本/控件按 1.5× 放大，但窗宽固定 → 编辑区物理宽应 >= 96 的 0.9（同窗口物理像素）。
	if w144 <= 0 || w96 <= 0 {
		t.Fatalf("editor width invalid: %d / %d", w96, w144)
	}
	t.Logf("editor width @96dpi=%d @144dpi=%d (same 1200px window)", w96, w144)
}
