package main

// ui_v31_shell_titlebar_windows_test.go · v31 D31-01 标题栏与布局 组3 (D3111–D3115)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31t() *nativeWindow {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
	return d
}

// D3111: 品牌/空白拖动区→hitCaption。
func TestV31BrandBlankDrag(t *testing.T) {
	d := v31t()
	bar := d.layout.topBar
	theme, _, _ := d.topBarControls(bar)
	mods := d.topBarModules(bar, theme.Left)
	bx := bar.Left + (mods[0].Left-bar.Left)/2
	if got := d.hitTestClient(d.layout.client, bx, bar.Top+(bar.Bottom-bar.Top)/2); got != hitCaption {
		t.Fatalf("brand blank should be hitCaption got %d", got)
	}
}

// D3112: 主题/设置控制→hitClient(不触发拖动)。
func TestV31ThemeSettingsNoDrag(t *testing.T) {
	d := v31t()
	bar := d.layout.topBar
	theme, settings, _ := d.topBarControls(bar)
	for name, r := range map[string]wapi.RECT{"theme": theme, "settings": settings} {
		cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
		if got := d.hitTestClient(d.layout.client, cx, cy); got != hitClient {
			t.Fatalf("%s should be hitClient got %d", name, got)
		}
	}
}

// D3113: 窗口按钮(最小/最大/关闭)在顶栏内不裁切。
func TestV31WindowButtonsInBar(t *testing.T) {
	d := v31t()
	bar := d.layout.topBar
	_, _, caps := d.topBarControls(bar)
	for i := range caps {
		if caps[i].Left < bar.Left || caps[i].Right > bar.Right {
			t.Fatalf("cap %d clipped: %+v", i, caps[i])
		}
	}
}

// D3114: 导航文字/图标区有效边距(模块 tab 非空且在主题左侧内)。
func TestV31NavMargins(t *testing.T) {
	d := v31t()
	bar := d.layout.topBar
	theme, _, _ := d.topBarControls(bar)
	mods := d.topBarModules(bar, theme.Left)
	if len(mods) == 0 { t.Fatalf("no module tabs") }
	for i, m := range mods {
		if m.Right <= m.Left || m.Right > theme.Left+1 {
			t.Fatalf("module %d margin invalid: %+v", i, m)
		}
	}
}

// D3115: 最大化无边框，角落命中 hitCaption。
func TestV31MaximizedNoBorder(t *testing.T) {
	d := v31t()
	d.maximized = true
	rect := d.layout.client
	bord := d.px(6)
	if got := d.hitTestClient(rect, rect.Left+bord/2, rect.Top+bord/2); got != hitCaption {
		t.Fatalf("maximized corner expected hitCaption got %d", got)
	}
}
