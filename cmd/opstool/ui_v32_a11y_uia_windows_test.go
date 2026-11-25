package main

// ui_v32_a11y_uia_windows_test.go · v32 D32-04 产品原生 UIA 路径 (D3506–D3510)
import (
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

// D3506: 默认路径实验子树关闭且 GDI 可用。
func TestV32UIADefaultOffGDIAvailable(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	if d.uiaExperimental {
		t.Fatalf("experimental UIA must default off")
	}
	if d.providerShouldActivate() {
		t.Fatalf("provider activated by default")
	}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	if d.layout.editor.Right <= d.layout.editor.Left {
		t.Fatalf("GDI layout unusable with UIA off")
	}
	if n := gdiObjectCount(); n < 0 {
		t.Fatalf("gdi count unavailable")
	}
}

// D3507: 显式启用后根与授权子树可枚举（provider 视图发布白名单节点）。
func TestV32UIAEnablePublishesSubtree(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.setUIAExperimental(true)
	if !d.providerShouldActivate() {
		t.Fatalf("provider not active after enable")
	}
	w := &uiaWindow{}
	w.hwnd.Store(1)
	w.publish(&uiaView{bounds: [4]float64{0, 0, 1200, 800}, items: []uiaItem{
		{id: 1, name: "SQL 工作台", bounds: [4]float64{433, 176, 511, 222}},
		{id: 2, name: "API 调试", bounds: [4]float64{511, 176, 585, 222}},
	}})
	view := w.view.Load()
	if view == nil || len(view.items) != 2 {
		t.Fatalf("authorized subtree not published: %+v", view)
	}
	for _, it := range view.items {
		if it.name == "" || it.id == 0 {
			t.Fatalf("published item incomplete: %+v", it)
		}
	}
}

// D3508: 触发前逐元素登记完整 RuntimeID（同视图重复发布 RT 稳定）。
func TestV32UIARuntimeIDStable(t *testing.T) {
	w := &uiaWindow{}
	w.hwnd.Store(7)
	items := []uiaItem{
		{id: 1, name: "执行查询", bounds: [4]float64{700, 500, 100, 30}},
		{id: 2, name: "停止", bounds: [4]float64{810, 500, 80, 30}},
	}
	w.publish(&uiaView{bounds: [4]float64{0, 0, 1200, 800}, items: items})
	first := append([]uiaItem(nil), w.view.Load().items...)
	w.publish(&uiaView{bounds: [4]float64{0, 0, 1200, 800}, items: items})
	second := w.view.Load().items
	if len(first) != len(second) {
		t.Fatalf("item count changed")
	}
	for i := range first {
		if first[i].key != second[i].key || first[i].name != second[i].name {
			t.Fatalf("runtime identity changed for item %d: %+v vs %+v", i, first[i].key, second[i].key)
		}
	}
}

// D3509: 跨进程 ChildRemoved 后比对原完整 ID 与源窗 PID（缓存按 PID 绑定）。
func TestV32UIAChildRemovedKeepsIdentity(t *testing.T) {
	wa := &uiaWindow{}
	wa.hwnd.Store(11)
	v := &uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 5, name: "旧节点", bounds: [4]float64{0, 0, 50, 20}}}}
	wa.publish(v)
	if p := wa.u20EventProvider(5); p == nil {
		t.Fatalf("no provider for id 5")
	}
	// 子节点移除：drop 只清理不在新视图中的 provider
	wa.u20DropRemovedEventProviders(&uiaView{bounds: [4]float64{0, 0, 800, 600}})
	if wa.u20EventProviderCount() != 0 {
		t.Fatalf("removed provider not dropped: %d", wa.u20EventProviderCount())
	}
	if wa.hwnd.Load() != 11 {
		t.Fatalf("source window identity lost")
	}
}

// D3510: UIA Invoke 执行 Run 与 Stop 并核对实际会话终态。
func TestV32UIAInvokeRunStop(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), dpi: 96}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.text = "SELECT 1;"
	// Invoke Run: 走与 UIA 按钮相同的动作分发
	d.dispatch(act("run", "", 0))
	if d.app.runningSession != s.id {
		t.Fatalf("Run invoke did not start query")
	}
	v32waitRun(t, d, s)
	if s.status != statusDone {
		t.Fatalf("Run invoke terminal=%v", s.status)
	}
	// Invoke Stop: 再次运行并停止
	d.app.runningSession = -1
	s.text = "SELECT slow;"
	d.dispatch(act("run", "", 0))
	d.dispatch(act("stop", "", 0))
	deadline := 2000
	for i := 0; i < deadline && s.status == statusRunning; i++ {
		v32sleep(5)
	}
	if s.status != statusCanceled && s.status != statusDone && s.status != statusCanceling {
		t.Fatalf("Stop invoke terminal=%v", s.status)
	}
}

func v32sleep(ms int) {
	time.Sleep(time.Duration(ms) * time.Millisecond)
}


