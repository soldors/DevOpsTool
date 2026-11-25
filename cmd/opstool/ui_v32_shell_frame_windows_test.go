package main

// ui_v32_shell_frame_windows_test.go · v32 D32-01 首帧/负坐标/尺寸 (D3357–D3360)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v32win() *nativeWindow {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	return d
}

func v32rects(l layout) map[string]wapi.RECT {
	return map[string]wapi.RECT{"top": l.topBar, "side": l.sidebar, "editor": l.editor, "results": l.results, "split": l.splitter, "status": l.statusBar}
}

// D3357: 小工作区启动 —— 初始窗口夹紧在系统工作区内且客户区可容纳最小布局。
func TestV32SmallWorkareaClamp(t *testing.T) {
	d := v32win()
	for _, area := range []wapi.RECT{
		{Left: 0, Top: 0, Right: 800, Bottom: 600},
		{Left: 0, Top: 0, Right: 640, Bottom: 480},
	} {
		win := d.initialWindowRect(area)
		if win.Left < area.Left || win.Top < area.Top || win.Right > area.Right || win.Bottom > area.Bottom {
			t.Fatalf("window escapes small workarea %+v -> %+v", area, win)
		}
		if win.Right-win.Left <= 0 || win.Bottom-win.Top <= 0 {
			t.Fatalf("degenerate clamped window %+v", win)
		}
		l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: win.Right - win.Left, Bottom: win.Bottom - win.Top})
		if l.editor.Right <= l.editor.Left || l.results.Bottom <= l.results.Top {
			t.Fatalf("min layout not usable at %+v", area)
		}
	}
}

// D3358: 零原点与负原点全部主要布局矩形一致（平移不变）。
func TestV32NegativeOriginAllRects(t *testing.T) {
	d := v32win()
	w, h := int32(1400), int32(900)
	zero := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
	neg := d.computeLayout(wapi.RECT{Left: -1920, Top: -160, Right: -1920 + w, Bottom: -160 + h})
	zr, nr := v32rects(zero), v32rects(neg)
	for name, a := range zr {
		b := nr[name]
		if (a.Right - a.Left) != (b.Right - b.Left) || (a.Bottom - a.Top) != (b.Bottom - b.Top) {
			t.Fatalf("%s size differs zero=%+v neg=%+v", name, a, b)
		}
	}
}

// D3359: 紧凑/常规/宽屏三种宽度下编辑器、导航、结果区最小可见入口。
func TestV32ThreeWidthsVisibleEntries(t *testing.T) {
	d := v32win()
	for _, tc := range []struct {
		name string
		w, h int32
	}{{"compact", 900, 600}, {"normal", 1280, 800}, {"wide", 1920, 1000}} {
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: tc.w, Bottom: tc.h})
		l := d.layout
		if l.sidebar.Right-l.sidebar.Left <= 0 {
			t.Fatalf("%s sidebar not visible", tc.name)
		}
		if l.editor.Right-l.editor.Left <= 0 || l.results.Bottom-l.results.Top <= 0 {
			t.Fatalf("%s editor/results not visible", tc.name)
		}
		if l.splitter.Top < l.editor.Bottom-1 || l.splitter.Bottom > l.results.Top+1 {
			t.Fatalf("%s splitter not between", tc.name)
		}
		if tc.name == "compact" && !l.compact {
			t.Fatalf("900px should be compact")
		}
	}
}

// D3360: 详情已打开时首次布局，关闭后几何恢复原样。
func TestV32DetailFirstLayoutRestore(t *testing.T) {
	d := v32win()
	r := wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800}
	base := d.computeLayout(r)
	s := d.app.currentSession()
	s.object, s.objectAsset = "sales.orders", "orders-prod"
	d.app.inspector = true
	withDetail := d.computeLayout(r)
	if !withDetail.inspectorOn {
		t.Fatalf("inspector not laid out on first frame")
	}
	if withDetail.editor.Right > withDetail.inspector.Left+1 {
		t.Fatalf("editor overlaps inspector")
	}
	d.app.inspector = false
	d.closeInspector()
	restored := d.computeLayout(r)
	if restored.editor.Right != base.editor.Right || restored.results.Bottom != base.results.Bottom {
		t.Fatalf("geometry not restored after close: base=%+v got=%+v", base.editor, restored.editor)
	}
}
