package main

// v11 侧栏：默认收起、手动开关、点击不自动弹出。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV11SidebarDefaultsAndManualToggle(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	if d.explorerCollapsed {
		t.Fatal("左侧栏默认应为展开")
	}
	// 点击结果行/单元格只选中，不应切换左栏，也不再打开 SQL 右抽屉。
	d.dispatch(act("grid-row", "", 0))
	if d.explorerCollapsed || d.app.inspector {
		t.Fatal("点击结果行不应改动左栏或打开右抽屉")
	}
	// 旧 toggle-right 动作也统一走全局左侧栏开关。
	d.dispatch(act("toggle-right", "", 0))
	if !d.explorerCollapsed || d.app.inspector {
		t.Fatal("toggle-right 未收合全局左侧栏")
	}
	if l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)}); l.inspectorOn {
		t.Fatal("SQL 右详情抽屉必须保持不存在")
	}
	// 再次点击恢复。
	d.dispatch(act("toggle-right", "", 0))
	if d.explorerCollapsed || d.app.inspector {
		t.Fatal("toggle-right 未恢复全局左侧栏")
	}
	_ = s
}

func TestV11LeftSidebarToggle(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	before := d.explorerCollapsed
	d.dispatch(act("toggle-left", "", 0))
	if d.explorerCollapsed == before {
		t.Fatal("toggle-left 未切换左侧栏")
	}
	d.dispatch(act("toggle-left", "", 0))
	if d.explorerCollapsed != before {
		t.Fatal("toggle-left 第二次未还原")
	}
}

func TestV11DrawerWidthClamp(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.drawerWidth = 900
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1400), Bottom: d.px(800)})
	d.app.inspector = true
	l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1400), Bottom: d.px(800)})
	if l.inspectorOn || l.inspector.Right > l.inspector.Left {
		t.Fatal("SQL right drawer must be fully removed regardless drawerWidth/app.inspector")
	}
}
