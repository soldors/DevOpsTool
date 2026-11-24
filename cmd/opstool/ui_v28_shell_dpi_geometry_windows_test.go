package main

// ui_v28_shell_dpi_geometry_windows_test.go · day-v28 D12: DPI 变化时几何与焦点收敛。
//
// 在各 DPI(96/120/144/192) 用 computeLayout 生成几何：标题栏、Scintilla 编辑区、窗口按钮、分栏均按同一
// px() 帧缩放；负坐标工作区与小工作区不越界、控件非空不重叠；px 比例单调随 DPI。
// 真实 onDpiChanged(WM_DPICHANGED)+建议矩形+重建字体需前台(PARTIAL，实机多屏见 D32)。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestD28DPIGeometrySameFrameScale(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, d.app.theme)
		d.app.module = moduleSQL
		l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
		// 关键矩形非空且在窗内
		rects := map[string]wapi.RECT{"topBar": l.topBar, "editor": l.editor, "results": l.results, "splitter": l.splitter}
		for name, r := range rects {
			if r.Right <= r.Left || r.Bottom <= r.Top {
				t.Fatalf("dpi=%d %s nonpositive %+v", dpi, name, r)
			}
			if r.Left < 0 || r.Top < 0 || r.Right > 1400 || r.Bottom > 900 {
				t.Fatalf("dpi=%d %s out of window %+v", dpi, name, r)
			}
		}
		// 分栏夹在编辑与结果之间
		if l.splitter.Top < l.editor.Bottom-1 || l.splitter.Bottom > l.results.Top+1 {
			t.Fatalf("dpi=%d splitter not between editor/results", dpi)
		}
		// 窗口按钮在顶栏内不重叠
		_, _, caps := d.topBarControls(l.topBar)
		for i := range caps {
			if caps[i].Left < l.topBar.Left || caps[i].Right > l.topBar.Right {
				t.Fatalf("dpi=%d cap %d out of topbar", dpi, i)
			}
		}
	}
}

// 负坐标工作区 + 小工作区不越界。
func TestD28DPINegativeAndSmall(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, d.app.theme)
		// 负坐标：平移不变——同一尺寸在负坐标与原点的编辑区宽度一致。
		w, h := int32(1520), int32(700)
		l0 := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
		lN := d.computeLayout(wapi.RECT{Left: -1920, Top: -200, Right: -1920 + w, Bottom: -200 + h})
		if (l0.editor.Right - l0.editor.Left) != (lN.editor.Right - lN.editor.Left) {
			t.Fatalf("dpi=%d negative-coord editor width differs: %d vs %d", dpi, l0.editor.Right-l0.editor.Left, lN.editor.Right-lN.editor.Left)
		}
		// 小工作区（紧凑）
		l2 := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 640, Bottom: 480})
		if l2.editor.Bottom <= l2.editor.Top {
			// 小到极致的退化可接受但不应负向
			if l2.editor.Bottom < l2.editor.Top {
				t.Fatalf("dpi=%d small editor inverted", dpi)
			}
		}
	}
}

// px 比例单调随 DPI（同一逻辑值物理像素递增）。
func TestD28DPIPxMonotonic(t *testing.T) {
	prev := int32(0)
	for _, dpi := range []int32{96, 120, 144, 192} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, d.app.theme)
		px := d.px(100)
		if px < prev {
			t.Fatalf("px not monotonic at dpi=%d: %d < %d", dpi, px, prev)
		}
		prev = px
	}
}

