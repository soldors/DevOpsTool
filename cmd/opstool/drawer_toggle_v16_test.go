package main

// v16 顶栏详情栏开关：命中标题栏测试 + 双态切换。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV16DrawerToggleHitTestNotCaption(t *testing.T) {
	d, _ := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)}
	for _, maximized := range []bool{false, true} {
		d.maximized = maximized
		bar := rect
		bar.Bottom = d.px(topBarHeight)
		_, settings, _ := d.topBarControls(bar)
		size := d.px(28)
		toggle := box(settings.Right+d.px(6), bar.Top+(bar.Bottom-bar.Top-size)/2, size, size)
		cx, cy := (toggle.Left+toggle.Right)/2, (toggle.Top+toggle.Bottom)/2
		if got := d.hitTestClient(rect, cx, cy); got != hitClient {
			t.Fatalf("maximized=%v 点击按钮中心命中 %d，应为 HTCLIENT(1)", maximized, got)
		}
	}
}

func TestV16DrawerToggleState(t *testing.T) {
	d, _ := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	d.app.theme = newTheme(false)
	if d.app.inspector {
		t.Fatal("默认应为收起")
	}
	d.dispatch(act("toggle-drawer", "", 0))
	if !d.app.inspector {
		t.Fatal("toggle-drawer 未展开详情栏")
	}
	d.dispatch(act("toggle-drawer", "", 0))
	if d.app.inspector {
		t.Fatal("toggle-drawer 未收起详情栏")
	}
	d.dispatch(act("toggle-drawer", "", 0))
	d.closeInspector()
	if d.app.inspector {
		t.Fatal("× 关闭后仍为展开态（顶栏图标会残留高亮）")
	}
}
