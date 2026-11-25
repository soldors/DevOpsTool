package main

// ui_v33_shell_chrome_windows_test.go · v33 D33-01 标题栏（D3616–D3618）
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v33chromeWin(t *testing.T, w, h int32) (*nativeWindow, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.app.currentSession().assetID = "orders-prod"
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, dc
}

// D3616: 品牌区命中拖动（hitCaption）且与导航项不重叠。
func TestV33BrandHitCaption(t *testing.T) {
	d, dc := v33chromeWin(t, 1400, 900)
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	bar := d.layout.topBar
	theme, _, _ := d.topBarControls(bar)
	mods := d.topBarModules(bar, theme.Left)
	if len(mods) == 0 {
		t.Fatalf("no module tabs")
	}
	// 品牌/空白：首个模块之前
	bx := bar.Left + (mods[0].Left-bar.Left)/2
	by := bar.Top + (bar.Bottom-bar.Top)/2
	if got := d.hitTestClient(d.layout.client, bx, by); got != hitCaption {
		t.Fatalf("brand area hit=%d want hitCaption", got)
	}
	// 导航项命中必须落在模块页签矩形内且不是 caption
	for i, m := range mods {
		if cx, cy := (m.Left+m.Right)/2, (m.Top+m.Bottom)/2; cx > bar.Left && cy > bar.Top {
			hit, ok := d.hits.at(cx, cy)
			if !ok || hit.action.kind != "module" {
				t.Fatalf("module %d center resolves to %+v", i, hit.action)
			}
		}
	}
}

// D3617: 设置与主题按钮命中互斥（相邻矩形不覆盖）。
func TestV33SettingsExclusive(t *testing.T) {
	d, dc := v33chromeWin(t, 1400, 900)
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	bar := d.layout.topBar
	theme, settings, caps := d.topBarControls(bar)
	rects := []struct {
		name string
		r    wapi.RECT
	}{{"theme", theme}, {"settings", settings}, {"min", caps[0]}, {"max", caps[1]}, {"close", caps[2]}}
	for i := range rects {
		for j := i + 1; j < len(rects); j++ {
			a, b := rects[i].r, rects[j].r
			if a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom {
				t.Fatalf("%s overlaps %s", rects[i].name, rects[j].name)
			}
		}
		hit, ok := d.hits.at((rects[i].r.Left+rects[i].r.Right)/2, (rects[i].r.Top+rects[i].r.Bottom)/2)
		if !ok {
			t.Fatalf("%s center not hit", rects[i].name)
		}
		wantKind, wantArg := "", ""
		switch rects[i].name {
		case "theme":
			wantKind = "theme"
		case "settings":
			wantKind = "settings"
		case "min":
			wantKind, wantArg = "caption", "min"
		case "max":
			wantKind, wantArg = "caption", "max"
		case "close":
			wantKind, wantArg = "caption", "close"
		}
		if hit.action.kind != wantKind || (wantArg != "" && hit.action.a != wantArg) {
			t.Fatalf("%s center resolves to %q/%q want %q/%q", rects[i].name, hit.action.kind, hit.action.a, wantKind, wantArg)
		}
	}
}

// D3618: 最大化后窗控变为还原按钮，且点击模型回到还原态。
func TestV33RestoreButtonWhenMaximized(t *testing.T) {
	d, dc := v33chromeWin(t, 1400, 900)
	defer freeDC(0, dc)
	d.maximized = true
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
	d.paintFrame(dc, d.layout.client, false)
	bar := d.layout.topBar
	_, _, caps := d.topBarControls(bar)
	// 最大化时中间按钮仍注册为 caption，但语义变为「还原」（标签与图标回到还原态）
	found := false
	for _, c := range caps {
		if hit, ok := d.hits.at((c.Left+c.Right)/2, (c.Top+c.Bottom)/2); ok {
			if hit.action.kind == "caption" && hit.action.a == "max" && hit.label == "还原" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("maximized window control not switched to restore semantics")
	}
	// 最大化时角落属标题栏（无缩放边）
	bord := d.px(6)
	if got := d.hitTestClient(d.layout.client, d.layout.client.Left+bord/2, d.layout.client.Top+bord/2); got != hitCaption {
		t.Fatalf("maximized corner hit=%d want hitCaption", got)
	}
}

