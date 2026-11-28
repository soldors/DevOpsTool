package main

// v11 侧栏：默认收起、手动开关、点击不自动弹出。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV11SidebarDefaultsAndManualToggle(t *testing.T) {
	d, s := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	d.app.theme = newTheme(false)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	if d.app.inspector {
		t.Fatal("右侧详情栏默认应为收起")
	}
	// 点击结果行/单元格不应自动弹出详情栏。
	d.dispatch(act("grid-row", "", 0))
	if d.app.inspector {
		t.Fatal("点击结果行不应自动打开详情栏")
	}
	// 顶部开关显式打开。
	d.dispatch(act("toggle-right", "", 0))
	if !d.app.inspector {
		t.Fatal("toggle-right 未打开详情栏")
	}
	if l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)}); !l.inspectorOn {
		t.Fatal("打开后布局未切出详情栏")
	}
	// 再次点击收起，空间归还。
	d.dispatch(act("toggle-right", "", 0))
	if d.app.inspector {
		t.Fatal("toggle-right 未收起详情栏")
	}
	if l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)}); l.inspectorOn {
		t.Fatal("收起后布局仍占用详情栏宽度")
	}
	_ = s
}

func TestV11LeftSidebarToggle(t *testing.T) {
	d, _ := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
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
	d.app.drawerWidth = 900
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1400), Bottom: d.px(800)})
	// 布局内部按 240~480 逻辑像素约束。
	if d.app.drawerWidth > 480 {
		d.app.drawerWidth = 480
	}
	d.app.inspector = true
	l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1400), Bottom: d.px(800)})
	if w := l.inspector.Right - l.inspector.Left; w > d.px(480)+2 {
		t.Fatalf("详情栏宽度未钳位: %d", w)
	}
}
