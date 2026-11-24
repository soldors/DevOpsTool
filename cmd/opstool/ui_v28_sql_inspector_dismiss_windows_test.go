package main

// ui_v28_sql_inspector_dismiss_windows_test.go · day-v28 D21: 对象详情失效与回焦。
//
// closeInspector 置 focusAfterPaint=对象身份；applyFocusAfterPaint 恢复：原对象命中→该行；对象移出目录
// (无对象命中)但存在搜索框→搜索框；两者皆无→焦点不变(不误跳)。执行目标不漂移；旧详情失效。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func d21Win() (*nativeWindow, *session) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = "orders-prod"
	s.object = "sales.orders"
	s.objectAsset = "orders-prod"
	d.app.inspector = true
	return d, s
}


// 原对象仍可见（relations 命中按身份） → 焦点回该行。
func TestD21DismissRefocusObject(t *testing.T) {
	d, _ := d21Win()
	d.hits.reset()
	objHit := act2("object", "orders-prod", "sales.orders")
	objHit.catalog = d.app.currentSession().catalogRowScope()
	d.hits.addFocus(box(0, 100, 200, 20), objHit, "sales.orders")
	d.closeInspector()
	d.applyFocusAfterPaint()
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok || !((r.action.kind == "object" && r.action.a == "orders-prod" && r.action.b == "sales.orders") || (r.action.kind == "catalog-item" && r.action.b == "sales.orders")) {
		t.Fatalf("did not refocus object: %+v", r.action)
	}
}

// 对象移出目录，仅有搜索框 → 焦点回搜索框。
func TestD21DismissFallbackSearch(t *testing.T) {
	d, _ := d21Win()
	d.hits.reset()
	d.hits.addFocus(box(0, 100, 200, 20), act("sql-obj-search", "", 0), "搜索对象")
	d.closeInspector()
	d.applyFocusAfterPaint()
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok || r.action.kind != "sql-obj-search" {
		t.Fatalf("did not fallback to search: %+v", r.action)
	}
}

// 既无对象也无搜索框 → 焦点不变（不误跳）。
func TestD21DismissNoTargetKeepsFocus(t *testing.T) {
	d, _ := d21Win()
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 100, 20), act("module", "", 0), "m")
	d.focusIndex = 0
	d.closeInspector()
	d.applyFocusAfterPaint()
	if d.focusIndex != 0 {
		t.Fatalf("focus moved when no target: %d", d.focusIndex)
	}
}

// closeInspector 清 inspector、执行目标不变、旧详情失效。
func TestD21DismissInvalidates(t *testing.T) {
	d, s := d21Win()
	d.closeInspector()
	if d.app.inspector {
		t.Fatalf("inspector not closed")
	}
	if s.assetID != "orders-prod" {
		t.Fatalf("exec target drifted: %q", s.assetID)
	}
}


