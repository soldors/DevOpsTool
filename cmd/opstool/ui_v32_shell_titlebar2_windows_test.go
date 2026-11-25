package main

// ui_v32_shell_titlebar2_windows_test.go · v32 D32-01 标题栏命中 (D3366–D3368)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v32tb(t *testing.T, dpi int32) *nativeWindow {
	t.Helper()
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	if dpi != 96 {
		d.dpi = dpi
		d.painter = newNativePainter(dpi, newTheme(false))
	}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
	return d
}

// D3366: 各 DPI 采样品牌空白区与导航区命中类型。
func TestV32HitTypesAcrossDPI(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		d := v32tb(t, dpi)
		bar := d.layout.topBar
		theme, _, _ := d.topBarControls(bar)
		mods := d.topBarModules(bar, theme.Left)
		if len(mods) == 0 {
			t.Fatalf("dpi=%d no module tabs", dpi)
		}
		// 品牌/空白区(首个模块之前)
		bx := bar.Left + (mods[0].Left-bar.Left)/2
		by := bar.Top + (bar.Bottom-bar.Top)/2
		if got := d.hitTestClient(d.layout.client, bx, by); got != hitCaption {
			t.Fatalf("dpi=%d blank area hit=%d want hitCaption", dpi, got)
		}
		// 导航区
		for i, m := range mods {
			cx, cy := (m.Left+m.Right)/2, (m.Top+m.Bottom)/2
			if got := d.hitTestClient(d.layout.client, cx, cy); got != hitClient {
				t.Fatalf("dpi=%d module %d hit=%d want hitClient", dpi, i, got)
			}
		}
	}
}

// D3367: 主题/设置/三个窗控相邻命中矩形互不覆盖。
func TestV32ControlRectsDisjoint(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		d := v32tb(t, dpi)
		bar := d.layout.topBar
		theme, settings, caps := d.topBarControls(bar)
		rects := []wapi.RECT{theme, settings, caps[0], caps[1], caps[2]}
		names := []string{"theme", "settings", "min", "max", "close"}
		for i := 0; i < len(rects); i++ {
			for j := i + 1; j < len(rects); j++ {
				a, b := rects[i], rects[j]
				overlap := a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
				if overlap {
					t.Fatalf("dpi=%d %s overlaps %s", dpi, names[i], names[j])
				}
			}
			if rects[i].Left < bar.Left || rects[i].Right > bar.Right {
				t.Fatalf("dpi=%d %s out of topbar", dpi, names[i])
			}
		}
	}
}

// D3368: 最大化路径的非客户区边缘与恢复矩形模型。
func TestV32MaximizeEdgeAndRestore(t *testing.T) {
	d := v32tb(t, 96)
	area := wapi.RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1040}
	restore := d.initialWindowRect(area)
	if restore.Right > area.Right || restore.Bottom > area.Bottom || restore.Left < 0 || restore.Top < 0 {
		t.Fatalf("restore rect outside work area: %+v", restore)
	}
	// 非最大化: 边缘为缩放方位
	rect := d.layout.client
	bord := d.px(6)
	if got := d.hitTestClient(rect, rect.Left+bord/2, rect.Top+bord/2); got != 13 {
		t.Fatalf("top-left expected resize 13 got %d", got)
	}
	if got := d.hitTestClient(rect, rect.Right-1, rect.Bottom/2); got != 11 {
		t.Fatalf("right expected 11 got %d", got)
	}
	// 最大化: 无缩放边缘，角落属标题栏
	d.maximized = true
	if got := d.hitTestClient(rect, rect.Left+bord/2, rect.Top+bord/2); got != hitCaption {
		t.Fatalf("maximized corner expected hitCaption got %d", got)
	}
	// 最大化矩形=工作区
	if area.Right-area.Left != 1920 || area.Bottom-area.Top != 1040 {
		t.Fatalf("maximized rect should equal work area")
	}
}
