package main

// ui_night30_shell_dpi_windows_test.go · night-v30 D10: DPI 变化的同帧一致性。
//
// 96/120/144/192 下 computeLayout：标题栏/编辑区/结果区/分栏在窗内、非空、分栏夹在编辑与结果之间、
// 窗口按钮在顶栏内不重叠；负坐标平移不变(修复负宽退化)；px 单调随 DPI 只缩放一次。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestN30DPISameFrame(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d)
		l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
		rs := map[string]wapi.RECT{"top": l.topBar, "editor": l.editor, "results": l.results, "split": l.splitter}
		for name, r := range rs {
			if r.Right <= r.Left || r.Bottom <= r.Top {
				t.Fatalf("dpi=%d %s nonpositive", dpi, name)
			}
			if r.Left < 0 || r.Top < 0 || r.Right > 1400 || r.Bottom > 900 {
				t.Fatalf("dpi=%d %s out", dpi, name)
			}
		}
		if l.splitter.Top < l.editor.Bottom-1 || l.splitter.Bottom > l.results.Top+1 {
			t.Fatalf("dpi=%d splitter not between", dpi)
		}
		_, _, caps := d.topBarControls(l.topBar)
		for i := range caps {
			if caps[i].Left < l.topBar.Left || caps[i].Right > l.topBar.Right {
				t.Fatalf("dpi=%d cap %d out", dpi, i)
			}
		}
	}
}

// 负坐标平移不变（修复负宽退化）。
func TestN30DPINegativeInvariant(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d)
		w, h := int32(1520), int32(700)
		l0 := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
		lN := d.computeLayout(wapi.RECT{Left: -1920, Top: -200, Right: -1920 + w, Bottom: -200 + h})
		if l0 != lN {
			t.Fatalf("dpi=%d layout differs after shifting origin: %+v vs %+v", dpi, l0, lN)
		}
	}
}

// px 单调随 DPI（只缩放一次）。
func TestN30DPIPxMonotonic(t *testing.T) {
	prev := int32(-1)
	for _, dpi := range []int32{96, 120, 144, 192} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d)
		px := d.px(100)
		if px < prev {
			t.Fatalf("px not monotonic at %d: %d<%d", dpi, px, prev)
		}
		prev = px
	}
}
