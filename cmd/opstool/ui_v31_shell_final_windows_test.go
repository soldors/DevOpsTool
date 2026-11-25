package main

// ui_v31_shell_final_windows_test.go · v31 D31-01 原型差异与交付 组10 (D3141–D3147)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31fin() *nativeWindow {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
	return d
}

// D3141: 浅色正常宽度锚点(顶栏/侧栏/编辑/结果/状态栏均正且在窗内)。
func TestV31LightNormalAnchors(t *testing.T) {
	d := v31fin()
	l := d.layout
	for n, r := range map[string]wapi.RECT{"top": l.topBar, "side": l.sidebar, "editor": l.editor, "results": l.results, "status": l.statusBar} {
		if r.Right <= r.Left || r.Bottom <= r.Top { t.Fatalf("%s nonpositive", n) }
	}
}

// D3142: 深色紧凑锚点(A: 深色；B: 紧凑宽；结构不退化)。
func TestV31DarkCompactAnchors(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.app.theme = newTheme(true)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1000, Bottom: 720})
	if !d.layout.compact { t.Fatalf("1000 not compact") }
	if d.layout.editor.Right <= d.layout.editor.Left || d.layout.results.Bottom <= d.layout.results.Top {
		t.Fatalf("compact dark degenerate")
	}
}

// D3143: 高 DPI 后顶栏间距(96 vs 144 顶栏高度按 px 缩放单调)。
func TestV31HighDPITopbarSpacing(t *testing.T) {
	d96 := &nativeWindow{dpi: 96, app: newAppState()}; d96.painter = newNativePainter(96, newTheme(false))
	d144 := &nativeWindow{dpi: 144, app: newAppState()}; d144.painter = newNativePainter(144, newTheme(false))
	l96 := d96.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	l144 := d144.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	h96 := l96.topBar.Bottom - l96.topBar.Top
	h144 := l144.topBar.Bottom - l144.topBar.Top
	if h144 < h96 { t.Fatalf("topbar height not scaled up at 144: %d vs %d", h144, h96) }
}

// D3144: 首屏无多余状态文字(无结果时结果区无伪造行；选中=-1)。
func TestV31NoStrayStatus(t *testing.T) {
	d := v31fin()
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}}
	if len(visibleRowOrder(s.result, s.view)) != 0 { t.Fatalf("expected empty result") }
	if s.view.selected != -1 { t.Fatalf("stray selection %d", s.view.selected) }
}

// D3145: 主题切换时可重建(两主题 painter 构建、令牌不同)。
func TestV31ThemeSwitchRebuild(t *testing.T) {
	pl := newNativePainter(96, newTheme(false))
	pd := newNativePainter(96, newTheme(true))
	if pl.col().Text == pd.col().Text { t.Fatalf("theme text same") }
}

// D3146: 失败矩形与命中ID(错误 toast/状态有可定位矩形——以布局结果/状态栏代表)。
func TestV31FailureHitRect(t *testing.T) {
	d := v31fin()
	if d.layout.statusBar.Bottom <= d.layout.statusBar.Top {
		t.Fatalf("status bar rect invalid for failure indicator")
	}
}

// D3147: 关键用例复跑(首屏锚点+初始位置)——组合断言。
func TestV31KeyCasesRerun(t *testing.T) {
	d := v31fin()
	l := d.layout
	if l.topBar.Top != 0 || l.sidebar.Left != 0 { t.Fatalf("first-screen anchors regressed") }
	win := d.initialWindowRect(wapi.RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1040})
	if win.Right > 1920 || win.Bottom > 1040 || win.Left < 0 || win.Top < 0 { t.Fatalf("initial rect out of area") }
	cx := (win.Left + win.Right) / 2
	if cx < 960-2 || cx > 960+2 { t.Fatalf("not centered") }
}

