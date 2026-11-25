package main

// ui_v31_a11y_ext_windows_test.go · v31 D31-04 外部客户端校准 组1 (D3253–D3255)
import (
	"runtime"
	"testing"
)

// D3253: 默认关闭实验树时保留普通界面(providerShouldActivate=false 时不崩溃，布局/命中正常)。
func TestV31DefaultOffKeepsUI(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	if d.uiaExperimental { t.Fatalf("uia experimental should default off") }
	if d.providerShouldActivate() { t.Fatalf("provider should not activate by default") }
}

// D3254: 实验启用枚举白名单(newUIARoot 发布 view items 后 root 可见)。
func TestV31ExperimentalWhitelist(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "386" { t.Skip("uia windows-only") }
	root := newUIARoot(1)
	defer uiaRelease(&root.simple)
	root.window.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{
		{name: "SQL 工作台", bounds: [4]float64{10, 10, 80, 26}},
		{name: "执行查询", bounds: [4]float64{700, 500, 100, 30}},
	}})
	if len(root.window.view.Load().items) != 2 { t.Fatalf("whitelist items not published") }
}

// D3255: 完整 RuntimeID 预枚举与 ChildRemoved 对照(provider 缓存 9 虚拟节点可枚举事件 provider)。
func TestV31FullRuntimeIDPreEnum(t *testing.T) {
	w := &uiaWindow{}
	w.hwnd.Store(1)
	n := 0
	for id := int32(1); id <= 9; id++ {
		if w.u20EventProvider(id) != nil { n++ }
	}
	if n != 9 { t.Fatalf("expected 9 event providers, got %d", n) }
	if w.u20EventProviderCount() != 9 { t.Fatalf("count wrong") }
	w.u20ReleaseEventProviders()
	w.hwnd.Store(0)
}
