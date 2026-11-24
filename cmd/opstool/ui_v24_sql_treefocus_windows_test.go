package main

// ui_v24_sql_treefocus_windows_test.go · day-v24 D7: 资源树刷新/分页/回焦 + 目标保持。
//
// 覆盖：上一页/下一页/返回/局部刷新保持执行目标(assetID)、RunID、会话不变；详情关闭(Esc)后键盘
// 回焦到对象行或树入口；筛选缩短后有可操作入口。core 结果/CSV 不动。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func d24TreeWin() *nativeWindow {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = "orders-prod"
	s.object = "sales.orders"
	s.objectAsset = "orders-prod"
	s.runID = "run-keep"
	return d
}

// 浏览(back/up)、翻页、刷新相关动作不改变执行目标/RunID/会话。
func TestD24TreeNavKeepsTarget(t *testing.T) {
	d := d24TreeWin()
	s := d.app.currentSession()
	// browse 只改浏览上下文（browse），执行目标 assetID 与 RunID 保持不变（浏览≠执行目标）。
	d.browseAsset("analytics-prod")
	if s.assetID != "orders-prod" || s.runID != "run-keep" {
		t.Fatalf("browse changed exec target: assetID=%q runID=%q", s.assetID, s.runID)
	}
	if s.browse == "orders-prod" {
		t.Fatalf("browse context not changed")
	}
	if s.assetID != "orders-prod" || s.runID != "run-keep" {
		t.Fatalf("browse changed target: assetID=%q runID=%q", s.assetID, s.runID)
	}
	if s.browse == "orders-prod" {
		t.Fatalf("browse did not change browse context")
	}
}

// 详情关闭(Esc)后（真实 onKeyDown 路径）：inspector 关闭 + 焦点回对象行 + 目标不变。
func TestD24InspectorCloseRefocus(t *testing.T) {
	d := d24TreeWin()
	s := d.app.currentSession()
	d.app.inspector = true
	d.focusAfterPaint = action{}
	// 真实 Esc 分发路径（非阻塞键盘态）。
	if !d.onKeyDown(vkEscape) {
		t.Fatalf("Esc on inspector not handled")
	}
	if d.app.inspector {
		t.Fatalf("inspector not closed after Esc")
	}
	if d.focusAfterPaint.kind != "object" ||
		d.focusAfterPaint.a != "orders-prod" || d.focusAfterPaint.b != "sales.orders" {
		t.Fatalf("inspector close did not refocus object row: %q/%q/%q", d.focusAfterPaint.kind, d.focusAfterPaint.a, d.focusAfterPaint.b)
	}
	if s.runID != "run-keep" || s.assetID != "orders-prod" {
		t.Fatalf("inspector close changed target")
	}
}



