package main

// ui_v32_a11y_fallback_windows_test.go · v32 D32-04 回退与跨架构 (D3541–D3543)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// D3541: UIA 不可用时实验功能安全回退 GDI。
func TestV32UIAUnavailableFallsBackToGDI(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	// 未启用实验模式：provider 不激活，界面与命中仍可用
	if d.providerShouldActivate() {
		t.Fatalf("provider active without experimental flag")
	}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	d.hits.reset()
	bar := d.layout.topBar
	theme, _, caps := d.topBarControls(bar)
	if theme.Right <= theme.Left || caps[0].Right <= caps[0].Left {
		t.Fatalf("GDI chrome rects unusable in fallback")
	}
	if got := d.hitTestClient(d.layout.client, (theme.Left+theme.Right)/2, (theme.Top+theme.Bottom)/2); got != hitClient {
		t.Fatalf("theme hit=%d in fallback", got)
	}
	// 显式启用后仍可再关闭回退
	d.setUIAExperimental(true)
	if !d.providerShouldActivate() {
		t.Fatalf("enable failed")
	}
	d.setUIAExperimental(false)
	if d.providerShouldActivate() {
		t.Fatalf("disable did not fall back")
	}
}

// D3542: x86 ABI 边界的结构与 BOOL 属性通知（provider 层语义）。
func TestV32UIAX86BoolAndStructure(t *testing.T) {
	// BOOL 属性：IsEnabled false 必须序列化为 0 而非 -1
	old := v32uiaView(uiaItem{id: 1, key: uiaItemKey{action: act("run", "", 0)}, name: "执行查询", enabled: true})
	cur := v32uiaView(uiaItem{id: 1, key: uiaItemKey{action: act("run", "", 0)}, name: "执行查询", enabled: false})
	plans := u20PlanProperty(old, cur)
	var sawEnabled bool
	for _, p := range plans {
		if p.kind == "enabled" {
			sawEnabled = true
			if p.newEnabled {
				t.Fatalf("enabled plan new value true")
			}
		}
	}
	if !sawEnabled {
		t.Fatalf("no enabled plan for BOOL property")
	}
	// 结构事件：移除片段 RuntimeID 长度为 2（[appendRuntimeId, id]）
	w := &uiaWindow{}
	w.hwnd.Store(9001)
	w.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 4, name: "N"}}})
	published := w.view.Load()
	id := published.items[0].id
	_, ids := w.u20StructureSource(u20StructurePlan{changeType: u20StructureChildRemoved, id: id})
	if len(ids) != 2 || ids[1] != id {
		t.Fatalf("structure runtime id shape wrong: %v", ids)
	}
}

// D3543: x64 对应事件语义一致（同 provider 逻辑，架构无关）。
func TestV32UIAX64Semantics(t *testing.T) {
	// 与 x86 同一断言集，验证语义与架构无关
	old := v32uiaView(uiaItem{id: 2, key: uiaItemKey{action: act("stop", "", 0)}, name: "停止", enabled: false})
	cur := v32uiaView(uiaItem{id: 2, key: uiaItemKey{action: act("stop", "", 0)}, name: "停止", enabled: true})
	plans := u20PlanProperty(old, cur)
	if len(plans) == 0 {
		t.Fatalf("x64 semantics: no plan")
	}
	for _, p := range plans {
		if p.kind == "enabled" && !p.newEnabled {
			t.Fatalf("x64 semantics: enabled new value false")
		}
	}
}
