package main

// ui_night30_shell_titlebar_windows_test.go · night-v30 D8: 标题栏显示及热区。
//
// 顶栏控件(主题/设置/最小/最大/关闭)与模块导航→hitClient(可点)；空白拖动区→hitCaption；边框缩放方位；
// 最大化无边框。控件/导航在顶栏内不越界(裁剪)。实机非客户区点击需专用前台(PARTIAL)。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func n30TitleWin() *nativeWindow {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	return d
}

func TestN30TitlebarHit(t *testing.T) {
	d := n30TitleWin()
	rect := d.layout.client
	bar := d.layout.topBar
	theme, settings, caps := d.topBarControls(bar)
	cases := map[string]wapi.RECT{"theme": theme, "settings": settings, "min": caps[0], "max": caps[1], "close": caps[2]}
	for name, r := range cases {
		cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
		if got := d.hitTestClient(rect, cx, cy); got != hitClient {
			t.Fatalf("%s should be hitClient got %d", name, got)
		}
		// 控件须在顶栏内
		if r.Left < bar.Left || r.Right > bar.Right || r.Top < bar.Top || r.Bottom > bar.Bottom {
			t.Fatalf("%s clipped out of topbar: %+v", name, r)
		}
	}
	for _, tab := range d.topBarModules(bar, theme.Left) {
		cx, cy := (tab.Left+tab.Right)/2, (tab.Top+tab.Bottom)/2
		if got := d.hitTestClient(rect, cx, cy); got != hitClient {
			t.Fatalf("module tab should be hitClient got %d", got)
		}
	}
	// 空白拖动区(首个模块左之前) → hitCaption
	mods := d.topBarModules(bar, theme.Left)
	bx := bar.Left + (mods[0].Left-bar.Left)/2
	by := bar.Top + (bar.Bottom-bar.Top)/2
	if got := d.hitTestClient(rect, bx, by); got != hitCaption {
		t.Fatalf("blank drag should be hitCaption got %d", got)
	}
}

// 边框缩放方位 + 最大化无边框。
func TestN30TitlebarBorder(t *testing.T) {
	d := n30TitleWin()
	rect := d.layout.client
	bord := d.px(6)
	if got := d.hitTestClient(rect, rect.Left+bord/2, rect.Top+bord/2); got != 13 {
		t.Fatalf("top-left expected 13 got %d", got)
	}
	if got := d.hitTestClient(rect, rect.Right-1, (rect.Top+rect.Bottom)/2); got != 11 {
		t.Fatalf("right expected 11 got %d", got)
	}
	d.maximized = true
	if got := d.hitTestClient(rect, rect.Left+bord/2, rect.Top+bord/2); got != hitCaption {
		t.Fatalf("maximized corner expected hitCaption got %d", got)
	}
}
