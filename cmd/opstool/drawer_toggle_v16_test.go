package main

// v16 顶栏详情栏开关：命中标题栏测试 + 双态切换。

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV16DrawerToggleHitTestNotCaption(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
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
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	if d.explorerCollapsed {
		t.Fatal("默认应展开左侧栏")
	}
	// 六个含左栏模块统一走 toggle-sidebar 路径。
	for _, m := range []module{moduleSQL, moduleAPI, moduleSSH, moduleTrace, moduleAudit, moduleAssets} {
		d.app.module = m
		d.explorerCollapsed = false
		if !d.leftSidebarAvailable() {
			t.Fatalf("module %v must have left sidebar", m)
		}
		d.dispatch(act("toggle-sidebar", "", 0))
		if !d.explorerCollapsed {
			t.Fatalf("module %v toggle-sidebar did not collapse", m)
		}
		d.dispatch(act("toggle-drawer", "", 0))
		if d.explorerCollapsed {
			t.Fatalf("module %v legacy toggle-drawer did not expand", m)
		}
	}
	// 顶栏按钮切换的持久化：ui.json 的 LeftCollapsed 应写 true，并可重新载入。
	d.app.module = moduleAPI
	d.explorerCollapsed = false
	d.dispatch(act("toggle-sidebar", "", 0))
	raw, err := os.ReadFile(d.workspaceConfigPath("ui.json"))
	if err != nil {
		t.Fatalf("read ui.json: %v", err)
	}
	var cfg uiConfig
	if json.Unmarshal(raw, &cfg) != nil || !cfg.LeftCollapsed {
		t.Fatalf("LeftCollapsed not persisted: %s", raw)
	}
	reopened := &nativeWindow{app: newAppState(), dpi: 96}
	loadUIConfig(reopened)
	if !reopened.explorerCollapsed {
		t.Fatal("loadUIConfig did not restore LeftCollapsed")
	}
	// 首页无左栏：按钮禁用态，点击不改变 explorerCollapsed。
	d.app.module = moduleHome
	d.explorerCollapsed = false
	if d.leftSidebarAvailable() {
		t.Fatal("moduleHome must not have a left sidebar")
	}
	d.dispatch(act("toggle-sidebar", "", 0))
	if d.explorerCollapsed {
		t.Fatal("moduleHome click must not toggle explorerCollapsed")
	}
}
