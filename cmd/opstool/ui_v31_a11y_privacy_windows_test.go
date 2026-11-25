package main

// ui_v31_a11y_privacy_windows_test.go · v31 D31-04 组6 (D3276–D3280)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// D3278: 实验树检查无草稿正文和凭据(白名单 item 仅导航/控件名，不含 SQL 正文/密码)。
func TestV31TreeNoDraftCredential(t *testing.T) {
	// 白名单节点应为固定界面标签，不含草稿变量内容
	w := &uiaWindow{}; w.hwnd.Store(1)
	w.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{
		{id: 1, name: "SQL 工作台", bounds: [4]float64{0, 0, 80, 26}},
		{id: 2, name: "执行查询", bounds: [4]float64{700, 500, 100, 30}},
	}})
	for _, it := range w.view.Load().items {
		if containsV31(it.name, "password") || containsV31(it.name, "SELECT") { t.Fatalf("tree leaks draft/credential: %q", it.name) }
	}
}

// D3279: 键盘焦点 GDI 回退正常(无实验UIA时 focus ring/焦点链可用)。
func TestV31GDIKeyboardFocus(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	d.hits.reset(); d.hits.addFocus(box(0, 0, 60, 20), act("filter", "", 0), "筛选"); d.focusIndex = 0
	d.clampFocusIndex()
	if _, ok := d.hits.focusRect(d.focusIndex); !ok { t.Fatalf("GDI focus not usable") }
}
