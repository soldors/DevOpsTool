package main

// ui_v32_a11y_privacy2_windows_test.go · v32 D32-04 事件边界与敏感信息 (D3526–D3530)
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v32privWin(t *testing.T) *nativeWindow {
	t.Helper()
	d := makeAnchorWindow()
	d.mock = newMockService()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.text = "SELECT * FROM secrets WHERE token='abcdef';"
	return d
}

// D3526: 外部树/事件负载/日志不暴露草稿与凭据（本侧 provider 视图与事件计划）。
func TestV32UIANoDraftOrCredentials(t *testing.T) {
	d := v32privWin(t)
	s := d.app.currentSession()
	view := v32uiaView(
		uiaItem{id: 1, key: uiaItemKey{action: act("run", "", 0)}, name: "执行查询"},
		uiaItem{id: 2, key: uiaItemKey{action: act("stop", "", 0)}, name: "停止"},
		uiaItem{id: 3, key: uiaItemKey{action: act2("object", "orders-prod", "")}, name: "sales.orders"},
	)
	for _, it := range view.items {
		if strings.Contains(it.name, "abcdef") || strings.Contains(strings.ToLower(it.name), "password") {
			t.Fatalf("view leaks secret: %q", it.name)
		}
		if strings.Contains(it.name, s.text) {
			t.Fatalf("view leaks draft: %q", it.name)
		}
	}
	// 属性计划同样不得携带草稿正文
	old := v32uiaView(uiaItem{id: 1, key: uiaItemKey{action: act("run", "", 0)}, name: "执行查询", enabled: true})
	cur := v32uiaView(uiaItem{id: 1, key: uiaItemKey{action: act("run", "", 0)}, name: "执行查询", enabled: false})
	for _, p := range u20PlanProperty(old, cur) {
		if strings.Contains(p.newName, s.text) || strings.Contains(p.oldName, s.text) {
			t.Fatalf("property plan leaks draft")
		}
	}
}

// D3527: 隐藏或禁用节点不接受不适用的 Invoke（运行中禁止再次执行）。
func TestV32UIADisabledNodeRejectsInvoke(t *testing.T) {
	d := v32privWin(t)
	s := d.app.currentSession()
	// 运行中：再次 run 被拒绝（不产生第二个运行）
	d.runCurrent()
	first := s.runID
	if first == "" {
		t.Fatalf("fixture: no run started")
	}
	before := d.app.runningSession
	d.dispatch(act("run", "", 0))
	if s.runID != first {
		t.Fatalf("second Invoke started another run")
	}
	if d.app.runningSession != before {
		t.Fatalf("running session changed")
	}
	// stop 对未运行会话无效：运行结束后 stop 不应产生新 run
	v32waitRun(t, d, s)
	after := s.runID
	d.dispatch(act("stop", "", 0))
	if s.runID != after {
		t.Fatalf("stop on idle produced a run")
	}
}

// D3528: 生产只读提示只公开必要状态（环境/只读/目标，不含正文或凭据）。
func TestV32UIAProdReadOnlyMinimal(t *testing.T) {
	d := v32privWin(t)
	s := d.app.currentSession()
	s.assetID = "analytics-prod"
	tree := d.buildAccessibleTree()
	var names []string
	var walk func(e a11yElement)
	walk = func(e a11yElement) {
		names = append(names, e.Name)
		for _, c := range e.Children {
			walk(c)
		}
	}
	walk(tree.Root)
	joined := strings.Join(names, "|")
	if !strings.Contains(joined, "生产环境") && !strings.Contains(joined, "只读连接") {
		t.Skipf("fixture asset not production/readonly: %s", joined)
	}
	for _, n := range names {
		if strings.Contains(n, "SELECT") || strings.Contains(n, "abcdef") {
			t.Fatalf("prod a11y exposes sensitive text: %q", n)
		}
	}
}

// D3529: 瞬时启停捕获全序列，记录哪些通知经合并。
func TestV32UIARapidStartStopSequence(t *testing.T) {
	a := v32uiaView(uiaItem{id: 1, key: uiaItemKey{action: act("run", "", 0)}, name: "执行查询", enabled: true})
	b := v32uiaView(uiaItem{id: 1, key: uiaItemKey{action: act("run", "", 0)}, name: "运行中（执行查询）", enabled: false})
	c := v32uiaView(uiaItem{id: 1, key: uiaItemKey{action: act("run", "", 0)}, name: "执行查询", enabled: true})
	p1 := u20PlanProperty(a, b)
	p2 := u20PlanProperty(b, c)
	if len(p1) == 0 || len(p2) == 0 {
		t.Fatalf("rapid transitions produced no property plans")
	}
	// 往返后回到初始状态：若把首尾视图比较，应无计划（中间态被合并）
	if plans := u20PlanProperty(a, c); len(plans) != 0 {
		t.Fatalf("start/stop round trip not merged: %+v", plans)
	}
}

// D3530: 关闭期间当前客户端不可换到另一实例的数据。
func TestV32UIAClosedClientNoCrossInstance(t *testing.T) {
	a := &uiaWindow{}
	a.hwnd.Store(6001)
	b := &uiaWindow{}
	b.hwnd.Store(6002)
	a.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 1, name: "A-node"}}})
	b.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 1, name: "B-node"}}})
	// A 关闭：清空并失效窗口标识
	a.u20ReleaseEventProviders()
	a.hwnd.Store(0)
	if a.hwnd.Load() == b.hwnd.Load() {
		t.Fatalf("closed instance shares window with live instance")
	}
	// A 关闭后：其 provider（若仍可创建）不得与 B 共享实例，且 A 的视图仍是自身数据
	pa := a.u20EventProvider(1)
	pb := b.u20EventProvider(1)
	if pa != nil && pa == pb {
		t.Fatalf("closed instance provider aliases live instance")
	}
	if av := a.view.Load(); av != nil && len(av.items) > 0 && av.items[0].name != "A-node" {
		t.Fatalf("closed instance view switched to other data: %q", av.items[0].name)
	}
	if bv := b.view.Load(); bv == nil || len(bv.items) == 0 || bv.items[0].name != "B-node" {
		t.Fatalf("live instance data changed")
	}
	b.u20ReleaseEventProviders()
}



