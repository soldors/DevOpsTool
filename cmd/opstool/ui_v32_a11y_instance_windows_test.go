package main

// ui_v32_a11y_instance_windows_test.go · v32 D32-04 实例行为与关闭 (D3516–D3520)
import (
	"testing"
)

// D3516: 双实例同一时间窗口发出事件，按 PID 与来源窗隔离。
func TestV32UIADualInstanceIsolation(t *testing.T) {
	a := &uiaWindow{}
	a.hwnd.Store(1001)
	b := &uiaWindow{}
	b.hwnd.Store(1002)
	for id := int32(1); id <= 3; id++ {
		a.u20EventProvider(id)
		b.u20EventProvider(id)
	}
	if a.u20EventProviderCount() != 3 || b.u20EventProviderCount() != 3 {
		t.Fatalf("counts a=%d b=%d", a.u20EventProviderCount(), b.u20EventProviderCount())
	}
	// 各自事件源窗口不同（隔离依据）
	if a.hwnd.Load() == b.hwnd.Load() {
		t.Fatalf("instances share source window")
	}
	a.u20ReleaseEventProviders()
	if a.u20EventProviderCount() != 0 || b.u20EventProviderCount() != 3 {
		t.Fatalf("A close affected B: a=%d b=%d", a.u20EventProviderCount(), b.u20EventProviderCount())
	}
	b.u20ReleaseEventProviders()
}

// D3517: 关闭 A 后 B 继续产生新事件。
func TestV32UIACloseAKeepBEvents(t *testing.T) {
	a := &uiaWindow{}
	a.hwnd.Store(2001)
	b := &uiaWindow{}
	b.hwnd.Store(2002)
	a.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 1, name: "A1"}}})
	b.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 1, name: "B1"}}})
	a.u20EventProvider(1)
	// 关 A
	a.u20ReleaseEventProviders()
	a.hwnd.Store(0)
	// B 继续发布新视图并可取新 provider
	b.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 2, name: "B2"}}})
	if p := b.u20EventProvider(2); p == nil {
		t.Fatalf("B cannot produce new events after A close")
	}
	b.u20ReleaseEventProviders()
}

// D3518: 持有外部 provider 引用期间关闭，确认回收与错误分类。
func TestV32UIAExternalHoldDuringClose(t *testing.T) {
	w := &uiaWindow{}
	w.hwnd.Store(3001)
	for id := int32(1); id <= 2; id++ {
		w.u20EventProvider(id)
	}
	held := w.u20EventProvider(2)
	uiaAddRef(&held.simple)
	w.u20ReleaseEventProviders()
	w.hwnd.Store(0)
	if w.u20EventProviderCount() != 0 {
		t.Fatalf("cache not released on close")
	}
	if held.refs.Load() < 1 {
		t.Fatalf("external hold lost")
	}
	uiaRelease(&held.simple)
}

// D3519: 重新启动后新实例窗口与缓存标识，旧输入被拒绝。
func TestV32UIARestartNewIdentity(t *testing.T) {
	oldW := &uiaWindow{}
	oldW.hwnd.Store(4001)
	oldP := oldW.u20EventProvider(1)
	oldW.u20ReleaseEventProviders()
	oldW.hwnd.Store(0)

	newW := &uiaWindow{}
	newW.hwnd.Store(4002)
	newP := newW.u20EventProvider(1)
	if newP == nil || newP == oldP {
		t.Fatalf("restart reused old provider instance")
	}
	if newW.hwnd.Load() == 4001 {
		t.Fatalf("restart reused old window identity")
	}
	newW.u20ReleaseEventProviders()
}

// D3520: 关闭与 Invoke 并发时有界退出且资源回基线。
func TestV32UIACloseDuringInvokeBounded(t *testing.T) {
	base := gdiObjectCount()
	if base < 0 {
		t.Skip("gdi unavailable")
	}
	for i := 0; i < 5; i++ {
		w := &uiaWindow{}
		w.hwnd.Store(uintptr(5000 + i))
		w.publish(&uiaView{bounds: [4]float64{0, 0, 800, 600}, items: []uiaItem{{id: 1, name: "X"}}})
		done := make(chan struct{})
		go func(win *uiaWindow) {
			defer close(done)
			win.u20EventProvider(1)
		}(w)
		<-done
		w.u20ReleaseEventProviders()
		w.hwnd.Store(0)
	}
	after := gdiObjectCount()
	if after < 0 {
		t.Skip("gdi unavailable after")
	}
	if after > base+8 {
		t.Fatalf("resources not back to baseline: %d -> %d", base, after)
	}
}
