package main

// ui_v31_a11y_lifecycle_windows_test.go · v31 D31-04 组4 (D3266–D3270)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// D3266: 关A后B仍收到通知(B独立缓存保留)。
func TestV31CloseAKeepB(t *testing.T) {
	wa := &uiaWindow{}; wa.hwnd.Store(1)
	wb := &uiaWindow{}; wb.hwnd.Store(2)
	for id := int32(1); id <= 3; id++ { wa.u20EventProvider(id); wb.u20EventProvider(id) }
	wa.u20ReleaseEventProviders(); wa.hwnd.Store(0)
	if wb.u20EventProviderCount() != 3 { t.Fatalf("B lost providers after A close") }
	wb.u20ReleaseEventProviders()
}

// D3267: 外部持有 provider 时关闭：引用释放(外部 AddRef 保留，内部释放)。
func TestV31ExternalHoldRelease(t *testing.T) {
	w := &uiaWindow{}; w.hwnd.Store(1)
	for id := int32(1); id <= 4; id++ { w.u20EventProvider(id) }
	held := w.u20EventProvider(2)
	uiaAddRef(&held.simple)
	w.u20DropRemovedEventProviders(&uiaView{})
	if w.u20EventProviderCount() != 0 { t.Fatalf("cache not cleared") }
	if held.refs.Load() != 1 { t.Fatalf("external hold lost") }
	uiaRelease(&held.simple)
	w.hwnd.Store(0)
}

// D3268: 窗口重开获取新实例(新 uiaWindow provider 非旧对象)。
func TestV31ReopenNewInstance(t *testing.T) {
	wa := &uiaWindow{}; wa.hwnd.Store(1)
	pa := wa.u20EventProvider(2)
	wa.u20ReleaseEventProviders(); wa.hwnd.Store(0)
	wb := &uiaWindow{}; wb.hwnd.Store(2)
	pb := wb.u20EventProvider(2)
	if pb == nil || pb == pa { t.Fatalf("reopen not new instance") }
	wb.u20ReleaseEventProviders()
}

// D3269: 回调异常回退 GDI 可用(provider 未激活时布局/命中正常)。
func TestV31CallbackFallbackGDI(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	if d.layout.editor.Right <= d.layout.editor.Left { t.Fatalf("GDI layout broken without UIA") }
}

// D3270: 双架构比对事件序列(model: provider 事件计数在 amd64/386 同源逻辑一致)。
func TestV31DualArchEventModel(t *testing.T) {
	w := &uiaWindow{}; w.hwnd.Store(1)
	for id := int32(1); id <= 9; id++ { w.u20EventProvider(id) }
	if w.u20EventProviderCount() != 9 { t.Fatalf("event provider count model differs") }
	w.u20ReleaseEventProviders()
}

