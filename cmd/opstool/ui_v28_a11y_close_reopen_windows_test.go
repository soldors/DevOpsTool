package main

// ui_v28_a11y_close_reopen_windows_test.go · day-v28 D18: UIA 关闭期外部引用与后续重开。
//
// 持有外部引用时关闭自有实例：迟到来事件被丢弃、provider 释放、外部引用有界释放；重开新实例归属新代
// (独立 hwnd/根)，旧实例外部引用仍有效至释放；pinned 对象跨关闭/重开无增长。amd64/386 与默认 GDI 适用。

import "testing"

func TestD28UiaCloseWithExternalRefThenReopen(t *testing.T) {
	base := u20PinnedCount()

	// 实例 A：开窗 + 缓存事件 provider + 外部持有 id=3
	a := &uiaWindow{}
	a.hwnd.Store(1)
	for id := int32(1); id <= 4; id++ {
		if a.u20EventProvider(id) == nil {
			t.Fatalf("A provider %d nil", id)
		}
	}
	held := a.u20EventProvider(3)
	uiaAddRef(&held.simple)

	// 关闭 A：释放缓存 provider，迟到来事件被丢弃（无监听/已移除 provider）。
	a.u20DropRemovedEventProviders(&uiaView{}) // 移除所有不在新视图的 provider
	if c := a.u20EventProviderCount(); c != 0 {
		t.Fatalf("A cache not cleared on close: %d", c)
	}
	if held.refs.Load() != 1 {
		t.Fatalf("external hold lost on close: refs=%d", held.refs.Load())
	}
	a.hwnd.Store(0)

	// 重开实例 B：新 hwnd/根，独立归属
	b := &uiaWindow{}
	b.hwnd.Store(2)
	bp := b.u20EventProvider(3)
	if bp == nil || bp == held {
		t.Fatalf("reopen provider not a new instance")
	}
	if b.u20EventProviderCount() == 0 {
		t.Fatalf("B cache empty")
	}

	// 释放 A 外部引用（有界）
	if refs := uiaRelease(&held.simple); refs != 0 {
		t.Fatalf("A external release residual refs=%d", refs)
	}
	b.u20ReleaseEventProviders()
	b.hwnd.Store(0)

	after := u20PinnedCount()
	if after > base {
		t.Fatalf("pinned leaked across close/reopen: base=%d after=%d", base, after)
	}
	t.Logf("close-with-external-ref + reopen ok: pinned base=%d after=%d", base, after)
}
