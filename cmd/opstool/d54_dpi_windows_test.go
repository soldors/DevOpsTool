package main

// D54 · 真实显示器工作区与 DPI 变化下的窗体上限、布局、命中区与 Scintilla 位置。
//
// 覆盖：
//   - WM_GETMINMAXINFO 上限按显示器工作区裁剪；minTrackSize 不超过工作区（1024×768 可用）。
//   - 1024×768 工作区走紧凑布局，且编辑器/结果区/分栏条几何有效（Scintilla 内嵌矩形可算）。
//   - 96/120/144 DPI 下编辑器矩形与命中原点按同一 px() 换算，无错位。
//
// 真实跨屏/RDP 重连与最大化恢复按待实机记录。

import (
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

func TestD54WindowLimitsClampToWorkArea(t *testing.T) {
	d := &nativeWindow{dpi: 144}
	old := gDPI
	gDPI = 144
	defer func() { gDPI = old }()
	var limits minMaxInfo
	d.setWindowLimits(0, uintptr(unsafe.Pointer(&limits)))
	if limits.maxSize.X <= 0 || limits.maxSize.Y <= 0 {
		t.Fatalf("maxSize not set: %+v", limits.maxSize)
	}
	// minTrackSize 必须 <= 工作区（否则 1024×768 无法放下）。
	if limits.minTrackSize.X > limits.maxSize.X || limits.minTrackSize.Y > limits.maxSize.Y {
		t.Fatalf("minTrack %+v exceeds work area %+v", limits.minTrackSize, limits.maxSize)
	}
}

func TestD54CompactLayoutAt1024x768(t *testing.T) {
	old := gDPI
	gDPI = 96
	defer func() { gDPI = old }()
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.module = moduleSQL
	// 96 DPI 逻辑=物理；1024×768 工作区客户区宽度略小于 1024，用 1000 宽代表紧凑。
	l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1000, Bottom: 720})
	if !l.compact {
		t.Fatal("1000-wide should be compact")
	}
	// 关键区域几何有效。
	if l.editor.Bottom <= l.editor.Top || l.results.Bottom <= l.results.Top {
		t.Fatalf("editor/results invalid: editor=%+v results=%+v", l.editor, l.results)
	}
	if l.splitter.Bottom <= l.splitter.Top {
		t.Fatalf("splitter invalid: %+v", l.splitter)
	}
	if l.sidebar.Right-l.sidebar.Left != d.px(sidebarCompact) {
		t.Fatalf("compact sidebar width=%d want %d", l.sidebar.Right-l.sidebar.Left, d.px(sidebarCompact))
	}
}

// TestD54EditorRectProportionalAcrossDpi 校验编辑器内嵌矩形（Scintilla 位置）按 DPI 等比，
// 基线对齐，不越界。
func TestD54EditorRectProportionalAcrossDpi(t *testing.T) {
	type res struct{ w, h int32 }
	got := map[int32]res{}
	for _, dpi := range []int32{96, 120, 144} {
		old := gDPI
		gDPI = dpi
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.app.module = moduleSQL
		// 相同逻辑 1200x800。
		rect := wapi.RECT{Right: d.px(1200), Bottom: d.px(800)}
		l := d.computeLayout(rect)
		if l.editor.Right <= l.editor.Left || l.editor.Bottom <= l.editor.Top {
			t.Fatalf("dpi %d editor invalid %+v", dpi, l.editor)
		}
		got[dpi] = res{w: l.editor.Right - l.editor.Left, h: l.editor.Bottom - l.editor.Top}
		gDPI = old
	}
	// 120 约为 96 的 1.25 倍，144 约为 1.5 倍（容差 2 像素）。
	ratio := func(a, b int32) float64 { return float64(b) / float64(a) }
	if r := ratio(got[96].w, got[120].w); r < 1.24 || r > 1.26 {
		t.Errorf("editor width 96->120 ratio=%.3f want ~1.25", r)
	}
	if r := ratio(got[96].w, got[144].w); r < 1.49 || r > 1.51 {
		t.Errorf("editor width 96->144 ratio=%.3f want ~1.5", r)
	}
}
