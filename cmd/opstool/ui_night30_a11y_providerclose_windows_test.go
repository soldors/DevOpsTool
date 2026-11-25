package main

// ui_night30_a11y_providerclose_windows_test.go · night-v30 D22: UIA provider 关闭期。
//
// 外部引用/事件订阅期间关闭实例：缓存 provider 释放、外部引用有界保留至释放、重开新实例稳定归属、
// pinned 全局对象跨关闭/重开无增长、默认 GDI 路径(无 listener)可用。
import "testing"

func TestN30UiaProviderCloseReopen(t *testing.T) {
	base := u20PinnedCount()
	// 实例 A：缓存 provider + 外部持有 id=2
	a := &uiaWindow{}
	a.hwnd.Store(1)
	for id := int32(1); id <= 4; id++ {
		if a.u20EventProvider(id) == nil { t.Fatalf("A provider %d nil", id) }
	}
	held := a.u20EventProvider(2)
	uiaAddRef(&held.simple)
	// 关闭 A：释放缓存，迟到事件丢弃，外部持有保留
	a.u20DropRemovedEventProviders(&uiaView{})
	if c := a.u20EventProviderCount(); c != 0 { t.Fatalf("A cache not cleared %d", c) }
	if held.refs.Load() != 1 { t.Fatalf("external hold lost %d", held.refs.Load()) }
	a.hwnd.Store(0)
	// 重开 B：新实例归属
	b := &uiaWindow{}
	b.hwnd.Store(2)
	bp := b.u20EventProvider(2)
	if bp == nil || bp == held { t.Fatalf("reopen not new instance") }
	// 释放 A 外部引用
	if refs := uiaRelease(&held.simple); refs != 0 { t.Fatalf("A release residual %d", refs) }
	b.u20ReleaseEventProviders()
	b.hwnd.Store(0)
	if after := u20PinnedCount(); after > base {
		t.Fatalf("pinned leaked: %d -> %d", base, after)
	}
}
