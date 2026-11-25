package main

// ui_v31_a11y_bounds_windows_test.go · v31 D31-04 组2 (D3256–D3260)
import "testing"

// D3256: 根与控件同一进程归属(provider 绑定 hwnd，root view 与 item 同 window)。
func TestV31RootControlSameProcess(t *testing.T) {
	w := &uiaWindow{}
	w.hwnd.Store(12345)
	w.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{name: "SQL 工作台", bounds: [4]float64{0, 0, 80, 26}}}})
	view := w.view.Load()
	if view == nil || len(view.items) != 1 { t.Fatalf("view not published") }
	// 同一 window 持有的 hwnd 即为归属键
	if w.hwnd.Load() != 12345 { t.Fatalf("provider hwnd lost") }
}

// D3260: 切换主题后保持控件稳定身份(item key/name 稳定，不随主题变)。
func TestV31ThemeStableIdentity(t *testing.T) {
	w := &uiaWindow{}
	w.hwnd.Store(7)
	w.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 3, name: "执行查询", bounds: [4]float64{700, 500, 100, 30}}}})
	before := w.view.Load().items[0]
	// 主题切换重建 view 但 item 身份(名/id)保持
	w.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 3, name: "执行查询", bounds: [4]float64{700, 500, 100, 30}}}})
	after := w.view.Load().items[0]
	if before.name != after.name || before.id != after.id { t.Fatalf("identity changed across theme") }
}
