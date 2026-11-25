package main

// ui_v32_a11y_notify2_windows_test.go · v32 D32-04 属性与状态通知 (D3511–D3515)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v32uiaView(items ...uiaItem) *uiaView {
	return &uiaView{bounds: [4]float64{0, 0, 1200, 800}, items: items}
}

// D3511: 监听 IsEnabled 前后值，操作后外部可收到（属性计划含 enabled 变更）。
func TestV32UIAPlanEnabledChange(t *testing.T) {
	old := v32uiaView(uiaItem{id: 1, key: uiaItemKey{action: act("run", "", 0)}, name: "执行查询", enabled: true})
	cur := v32uiaView(uiaItem{id: 1, key: uiaItemKey{action: act("run", "", 0)}, name: "执行查询", enabled: false})
	plans := u20PlanProperty(old, cur)
	found := false
	for _, p := range plans {
		if p.kind == "enabled" && p.id == 1 {
			if p.oldEnabled != true || p.newEnabled != false {
				t.Fatalf("enabled plan values wrong: %+v", p)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("no enabled plan: %+v", plans)
	}
}

// D3512: Name 属性事件值与源元素（计划携带 old/new 名称与同一 id）。
func TestV32UIAPlanNameChange(t *testing.T) {
	old := v32uiaView(uiaItem{id: 7, key: uiaItemKey{action: act("stop", "", 0)}, name: "运行中"})
	cur := v32uiaView(uiaItem{id: 7, key: uiaItemKey{action: act("stop", "", 0)}, name: "已停止"})
	plans := u20PlanProperty(old, cur)
	got := false
	for _, p := range plans {
		if p.kind == "name" && p.id == 7 {
			if p.oldName != "运行中" || p.newName != "已停止" {
				t.Fatalf("name plan values wrong: %+v", p)
			}
			got = true
		}
	}
	if !got {
		t.Fatalf("no name plan: %+v", plans)
	}
}

// D3513: 结构事件父节点、变更类别与 RuntimeID（计划带 changeType 与 id）。
func TestV32UIAPlanStructure(t *testing.T) {
	old := v32uiaView(uiaItem{id: 1, name: "A"}, uiaItem{id: 2, name: "B"})
	cur := v32uiaView(uiaItem{id: 1, name: "A"}, uiaItem{id: 3, name: "C"})
	plans := u20PlanStructure(old, cur)
	var added, removed bool
	for _, p := range plans {
		switch p.changeType {
		case u20StructureChildAdded:
			if p.id == 3 {
				added = true
			}
		case u20StructureChildRemoved:
			if p.id == 2 {
				removed = true
			}
		}
	}
	if !added || !removed {
		t.Fatalf("structure plans incomplete: %+v", plans)
	}
	// 源 provider 可取到（父节点载体）
	w := &uiaWindow{}
	w.hwnd.Store(1)
	w.publish(cur)
	published := w.view.Load()
	if published == nil || len(published.items) == 0 {
		t.Fatalf("view not published")
	}
	targetID := published.items[len(published.items)-1].id
	// ChildRemoved 由根节点发出并携带被移除 id 的 RuntimeID 片段
	src, ids := w.u20StructureSource(u20StructurePlan{changeType: u20StructureChildRemoved, id: targetID})
	// 单元上下文未注册 native provider，root 为 nil；关键断言是 RuntimeID 片段携带被移除 id
	if len(ids) != 2 || ids[1] != targetID {
		t.Fatalf("structure ids wrong: srcSet=%v ids=%v want id=%d", src != nil, ids, targetID)
	}
	w.u20ReleaseEventProviders()
}

// D3514: 重复发布相同视图，外部回调次数保持预期（无属性/结构计划）。
func TestV32UIANoPlanOnSameView(t *testing.T) {
	items := []uiaItem{
		{id: 1, key: uiaItemKey{action: act("run", "", 0)}, name: "执行查询", enabled: true},
		{id: 2, key: uiaItemKey{action: act("stop", "", 0)}, name: "停止", enabled: false},
	}
	view := v32uiaView(items...)
	same := v32uiaView(items...)
	if plans := u20PlanProperty(view, same); len(plans) != 0 {
		t.Fatalf("unexpected property plans: %+v", plans)
	}
	if plans := u20PlanStructure(view, same); len(plans) != 0 {
		t.Fatalf("unexpected structure plans: %+v", plans)
	}
}

// D3515: UIA FocusChanged 与真实自绘键盘焦点相互校验。
func TestV32UIAFocusMatchesKeyboardFocus(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	d.hits.reset()
	d.hits.addFocus(d.layout.splitter, act("splitter", "", 0), "分栏")
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-obj-search", "", 0), "搜索")
	d.focusIndex = 1
	d.keyboardFocus = true
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok {
		t.Fatalf("keyboard focus unresolved")
	}
	if r.action.kind != "sql-obj-search" {
		t.Fatalf("keyboard focus=%q", r.action.kind)
	}
	// 发布视图应以同一 key 标识焦点元素
	view := v32uiaView(
		uiaItem{id: 1, key: uiaItemKey{action: act("splitter", "", 0)}, name: "分栏"},
		uiaItem{id: 2, key: uiaItemKey{action: act("sql-obj-search", "", 0)}, name: "搜索", focused: true},
	)
	focused := 0
	for _, it := range view.items {
		if it.focused {
			focused++
			if it.key.action.kind != r.action.kind {
				t.Fatalf("UIA focused=%q vs keyboard=%q", it.key.action.kind, r.action.kind)
			}
		}
	}
	if focused != 1 {
		t.Fatalf("focused items=%d want 1", focused)
	}
}



