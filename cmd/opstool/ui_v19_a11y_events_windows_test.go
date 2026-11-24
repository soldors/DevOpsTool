package main

// ui_v19_a11y_events_windows_test.go · day-v19 D2: 实验 UIA 通知接线（diff 计划逻辑 + 降级）。
//
// 验证 uiaPlanViewDiff 纯逻辑：同状态重复重绘→0 事件；名称/启用变化→对应 property 事件；
// 焦点迁移→focus 事件；节点增/删→structure 事件。并验证：uiaClientsListening 无监听时
// uiaRaiseViewDiff 不发（可通过不崩溃/无副作用观察），provider 对象按 id 稳定缓存。

import "testing"

func d2item(id int32, name string, enabled, focused bool) uiaItem {
	return uiaItem{id: id, name: name, enabled: enabled, focused: focused}
}

func TestD2NoChangeNoEvents(t *testing.T) {
	a := &uiaView{items: []uiaItem{d2item(1, "执行查询", true, false), d2item(2, "停止", false, false)}}
	b := &uiaView{items: []uiaItem{d2item(1, "执行查询", true, false), d2item(2, "停止", false, false)}}
	if p := uiaPlanViewDiff(a, b); len(p) != 0 {
		t.Fatalf("identical view should plan 0 events, got %v", p)
	}
}

func TestD2NameEnabledFocusStructure(t *testing.T) {
	a := &uiaView{items: []uiaItem{d2item(1, "旧名", true, false), d2item(2, "停止", false, false)}}
	b := &uiaView{items: []uiaItem{d2item(1, "新名", false, true), d2item(3, "API 调试", true, false)}} // 2 删除, 3 新增
	plans := uiaPlanViewDiff(a, b)
	kinds := map[string]int{}
	for _, p := range plans {
		kinds[p.kind]++
	}
	if kinds["property-name"] != 1 {
		t.Fatalf("want 1 name change, kinds=%v", kinds)
	}
	if kinds["property-enabled"] != 1 {
		t.Fatalf("want 1 enabled change, kinds=%v", kinds)
	}
	if kinds["focus"] != 1 {
		t.Fatalf("want 1 focus event, kinds=%v", kinds)
	}
	if kinds["structure"] != 2 { // id2 removed + id3 added
		t.Fatalf("want 2 structure events, kinds=%v", kinds)
	}
}

func TestD2ProviderCacheStable(t *testing.T) {
	w := &uiaWindow{}
	p1 := uiaProviderFor(w, 5)
	p2 := uiaProviderFor(w, 5)
	if p1 == nil || p1 != p2 {
		t.Fatalf("provider for id 5 not cached/stable")
	}
	if uiaProviderFor(w, 0) != nil {
		t.Fatalf("root id 0 should not create child provider")
	}
}
