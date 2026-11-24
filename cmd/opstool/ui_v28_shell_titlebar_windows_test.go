package main

// ui_v28_shell_titlebar_windows_test.go · day-v28 D11: 标题栏真实操作与命中（几何/命中模型）。
//
// hitTestClient 区分：顶栏空白拖动区→hitCaption(2, 可拖动)；主题/设置/最小/最大/关闭/模块导航→hitClient(1)；
// 边框(非最大化)→缩放方位。默认居中窗口由 V801 几何覆盖。真实拖动/双击最大化/最小化/关闭需专用前台(PARTIAL)。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func d28TitleWin() *nativeWindow {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	return d
}

func center(r wapi.RECT) (int32, int32) { return (r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2 }

// 顶栏空白 → hitCaption（可拖动）；控件/导航 → hitClient。
func TestD28TitlebarHitRegions(t *testing.T) {
	d := d28TitleWin()
	rect := d.layout.client
	bar := d.layout.topBar
	theme, settings, captions := d.topBarControls(bar)
	// 控件区 → hitClient
	for name, r := range map[string]wapi.RECT{"theme": theme, "settings": settings, "min": captions[0], "max": captions[1], "close": captions[2]} {
		x, y := center(r)
		if got := d.hitTestClient(rect, x, y); got != hitClient {
			t.Fatalf("%s should be hitClient, got %d", name, got)
		}
	}
	// 模块导航 → hitClient
	for _, tab := range d.topBarModules(bar, theme.Left) {
		x, y := center(tab)
		if got := d.hitTestClient(rect, x, y); got != hitClient {
			t.Fatalf("module tab should be hitClient, got %d", got)
		}
	}
	// 顶栏空白（品牌区左侧、首个模块之前）→ hitCaption
	mods := d.topBarModules(bar, theme.Left)
	bx := bar.Left + (mods[0].Left-bar.Left)/2 // 品牌与首个模块之间的空白
	by := bar.Top + (bar.Bottom-bar.Top)/2
	if got := d.hitTestClient(rect, bx, by); got != hitCaption {
		t.Fatalf("titlebar blank should be hitCaption, got %d (x=%d, firstMod=%d)", got, bx, mods[0].Left)
	}
}

// 边框缩放（非最大化）：左上/下右等返回对应方位。
func TestD28TitlebarBorderResize(t *testing.T) {
	d := d28TitleWin()
	rect := d.layout.client
	bord := d.px(6)
	// 左上角
	if got := d.hitTestClient(rect, rect.Left+bord/2, rect.Top+bord/2); got != 13 {
		t.Fatalf("top-left corner expected topLeft(13), got %d", got)
	}
	// 右边中间
	if got := d.hitTestClient(rect, rect.Right-1, (rect.Top+rect.Bottom)/2); got != 11 {
		t.Fatalf("right edge expected right(11), got %d", got)
	}
	// 最大化时无边框 → 客户区
	d.maximized = true
	if got := d.hitTestClient(rect, rect.Left+bord/2, rect.Top+bord/2); got != hitCaption {
		t.Fatalf("maximized top-left in titlebar expected hitCaption, got %d", got)
	}
}


