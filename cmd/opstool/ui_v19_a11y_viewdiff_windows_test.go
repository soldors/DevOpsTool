package main

// ui_v19_a11y_viewdiff_windows_test.go · day-v19 D6: UIA 提交前后视图去重回归。
//
// 在内存中用合成快照验证 uiaPlanViewDiff 的“哪些变化应进入通知计划”：
//   - 同状态重复重绘（publish 相同 view）→ 0 事件（去重，不刷屏）；
//   - 有效状态切换（enabled/focused 变化）→ 恰好对应事件；
//   - 节点 ID 变化（同 key 复稳定 ID 由 publish 处理；这里验证不同 id 视为不同节点）；
//   - 关闭边界（view 变空 → 全部移除 → structure，且旧聚焦项不误发 focus）。
// 复用既有枚举/Invoke 回归仅作对照，不计入通知测试。

import "testing"

func d6v(items ...uiaItem) *uiaView { return &uiaView{items: items} }

func d6it(id int32, key string, enabled, focused bool) uiaItem {
	return uiaItem{id: id, key: uiaItemKey{action: action{kind: key}}, name: key, enabled: enabled, focused: focused}
}

func countKinds(plans []uiaPlanEvent) map[string]int {
	m := map[string]int{}
	for _, p := range plans {
		m[p.kind]++
	}
	return m
}

// 同状态重复重绘：0 事件（去重）。
func TestD6RepeatedSameStateNoEvents(t *testing.T) {
	v := d6v(d6it(1, "run", true, false), d6it(2, "stop", true, false))
	if p := uiaPlanViewDiff(v, v); len(p) != 0 {
		t.Fatalf("same view -> 0 events, got %v", p)
	}
	// 连续两次 publish 相同内容（新对象但等值）也 0。
	v2 := d6v(d6it(1, "run", true, false), d6it(2, "stop", true, false))
	if p := uiaPlanViewDiff(v, v2); len(p) != 0 {
		t.Fatalf("equal view -> 0 events, got %v", p)
	}
}

// 有效状态切换：只发对应事件，多余不刷屏。
func TestD6ValidStateSwitchExact(t *testing.T) {
	a := d6v(d6it(1, "run", true, false), d6it(2, "stop", false, false))
	b := d6v(d6it(1, "run", true, false), d6it(2, "stop", true, false)) // stop enabled true
	k := countKinds(uiaPlanViewDiff(a, b))
	if k["property-enabled"] != 1 || k["structure"] != 0 || k["focus"] != 0 {
		t.Fatalf("want exactly 1 enabled event, got %v", k)
	}
}

// 关闭边界：view 清空 → 全部移除 → structure N，且不发 focus。
func TestD6CloseBoundaryNoFocus(t *testing.T) {
	a := d6v(d6it(1, "run", true, true), d6it(2, "stop", true, false)) // run focused
	empty := d6v()
	k := countKinds(uiaPlanViewDiff(a, empty))
	if k["structure"] != 2 {
		t.Fatalf("close boundary want 2 structure, got %v", k)
	}
	if k["focus"] != 0 {
		t.Fatalf("close boundary should not emit focus, got %v", k)
	}
}

// 节点 ID 变化：视为不同节点（旧移除+新加入各 structure）。
func TestD6NodeIDChangeAsStructure(t *testing.T) {
	a := d6v(d6it(1, "run", true, false))
	b := d6v(d6it(9, "run", true, false)) // 同 key 不同 id
	k := countKinds(uiaPlanViewDiff(a, b))
	if k["structure"] != 2 { // id1 removed + id9 added
		t.Fatalf("id change want 2 structure, got %v", k)
	}
}
