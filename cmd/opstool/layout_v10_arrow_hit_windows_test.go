package main

import (
	"testing"
)

// TestV10DisabledArrowClickDoesNotSelectTab 最左端点击左箭头区域不得误选任何标签。
func TestV10DisabledArrowClickDoesNotSelectTab(t *testing.T) {
	d := tabsFixture(t, 16)
	paintSession(t, d)
	d.activateSession(0)
	paintSession(t, d)
	if d.tabScroll != 0 {
		t.Fatalf("首个标签应在最左: %d", d.tabScroll)
	}
	// 定位左箭头区域（当前应有右箭头 + 列表按钮，左箭头禁用无命中）。
	var probeX, probeY int32
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "tab-step" && h.action.n == 1 {
			probeX = h.rect.Left - d.px(24) // 左箭头应在右箭头左侧
			probeY = (h.rect.Top + h.rect.Bottom) / 2
			found = true
		}
	}
	if !found {
		t.Fatal("未找到右箭头命中")
	}
	hit, ok := d.hits.at(probeX, probeY)
	if ok && (hit.action.kind == "tab" || hit.action.kind == "tab-close") {
		t.Fatalf("禁用箭头区域误命中标签: kind=%s n=%d", hit.action.kind, hit.action.n)
	}
}
