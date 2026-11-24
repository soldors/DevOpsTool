package main

// ui_v23_res_tree_keyboard_windows_test.go · day-v23 D3: SQL 资源树键盘可达与目标隔离。
//
// 验证：焦点到资源树连接行后 Enter 激活(dispatch "browse"→browseAsset)只改浏览上下文、不改执行目标
// 与 RunID；Enter 到对象(action "object")打开详情亦不改执行目标；Tab 焦点链包含资源树行(可定位)。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func d23TreeWindow() *nativeWindow {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = ""
	s.object = ""
	s.runID = "run-keep"
	return d
}

// 焦点到资源树连接行 → Enter 激活：browse 改变，assetID/RunID 不变（浏览与执行目标分离）。
func TestD23TreeEnterBrowseKeepsTarget(t *testing.T) {
	d := d23TreeWindow()
	s := d.app.currentSession()
	row := box(d.layout.sidebar.Left+8, d.layout.sidebar.Top+40, d.layout.sidebar.Right-d.layout.sidebar.Left-16, 44)
	d.hits.reset()
	d.hits.addFocus(row, act2("browse", "analytics-prod", ""), "analytics-prod")
	d.focusIndex = len(d.hits.regions) - 1
	d.keyboardFocus = true
	handled := d.onKeyDown(vkReturn)
	if !handled {
		t.Fatalf("Enter on browse item not handled (keyboard inaccessible)")
	}
	if s.browse != "analytics-prod" {
		t.Fatalf("browse context not changed on Enter: %q", s.browse)
	}
	if s.assetID != "orders-prod" {
		t.Fatalf("exec target changed by browse Enter: %q", s.assetID)
	}
	if s.runID != "run-keep" {
		t.Fatalf("RunID changed by browse Enter: %q", s.runID)
	}
}

// 焦点到对象行 → Enter 打开详情(object)，执行目标不变。
func TestD23TreeEnterObjectKeepsTarget(t *testing.T) {
	d := d23TreeWindow()
	s := d.app.currentSession()
	row := box(d.layout.sidebar.Left+8, d.layout.sidebar.Top+90, d.layout.sidebar.Right-d.layout.sidebar.Left-16, 44)
	d.hits.reset()
	d.hits.addFocus(row, act2("object", "analytics-prod", "sales.orders"), "sales.orders")
	d.focusIndex = len(d.hits.regions) - 1
	d.keyboardFocus = true
	if !d.onKeyDown(vkReturn) {
		t.Fatalf("Enter on object item not handled")
	}
	if s.object != "sales.orders" {
		t.Fatalf("object not opened on Enter: %q", s.object)
	}
	if s.assetID != "orders-prod" {
		t.Fatalf("exec target changed by object Enter: %q", s.assetID)
	}
}

// Tab 焦点链可到达资源树行（addFocus 区域计入 focus 链）。
func TestD23TreeRowsInFocusChain(t *testing.T) {
	d := d23TreeWindow()
	row1 := box(10, 100, 200, 44)
	row2 := box(10, 150, 200, 44)
	d.hits.reset()
	d.hits.addFocus(row1, act2("browse", "orders-prod", ""), "orders-prod")
	d.hits.addFocus(row2, act2("browse", "analytics-prod", ""), "analytics-prod")
	// 起点 focusIndex=0；moveFocus 前进应能落到 browse 行。
	d.focusIndex = 0
	d.moveFocus(false)
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok || (r.action.kind != "browse") {
		t.Fatalf("Tab focus chain did not reach browse row: ok=%v kind=%q", ok, r.action.kind)
	}
	t.Logf("focus chain reached action kind=%q at index %d", r.action.kind, d.focusIndex)
}
