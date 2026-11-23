package main

import (
	"math"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestV11FragmentPointABI(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "386" {
		t.Skip("UIA point ABI is implemented for Windows x64 and x86")
	}
	root := newUIARoot(1)
	defer uiaRelease(&root.simple)
	root.window.publish(&uiaView{
		bounds: [4]float64{-1200, -30, 800, 600},
		items:  []uiaItem{{name: "SQL 工作台", bounds: [4]float64{-1177, 20, 70, 26}}},
	})
	var hit *uiaInterface
	this := uintptr(unsafe.Pointer(&root.fragmentRoot))
	x, y := math.Float64bits(-1164.5), math.Float64bits(23.25)
	point := uiaFragmentRootTable[3]
	var hr uintptr
	switch unsafe.Sizeof(uintptr(0)) {
	case 4:
		hr, _, _ = syscall.SyscallN(point, this, uintptr(uint32(x)), uintptr(x>>32),
			uintptr(uint32(y)), uintptr(y>>32), uintptr(unsafe.Pointer(&hit)))
	default:
		hr, _, _ = syscall.SyscallN(point, this, uintptr(x), uintptr(y), uintptr(unsafe.Pointer(&hit)))
	}
	if hr != uiaSOK || hit == nil {
		t.Fatalf("ElementProviderFromPoint: %#x, %p", hr, hit)
	}
	defer uiaRelease(hit)
	got, ok := hit.object.item()
	if !ok || got.name != "SQL 工作台" || got.id == 0 {
		t.Fatalf("point returned %+v", got)
	}
}

func TestV11InvokeRetiresWithRunID(t *testing.T) {
	root := newUIARoot(1)
	defer uiaRelease(&root.simple)
	window := root.window
	key := uiaItemKey{action: act("stop", "", 0), session: 2, runID: "first"}
	window.publish(&uiaView{items: []uiaItem{{key: key, enabled: true}}})
	first := window.view.Load().items[0]
	var child *uiaInterface
	window.childRef(first, &child)
	defer uiaRelease(child)
	count := 0
	post := func(item uiaItem, focus bool) {
		if item.key.runID != "first" || focus {
			t.Fatalf("unexpected queued UIA request: %+v", item)
		}
		count++
	}
	window.post.Store(&post)
	if code := uiaInvoke(child); code != uiaSOK || count != 1 {
		t.Fatalf("Invoke %#x, queued %d", code, count)
	}
	key.runID = "second"
	window.publish(&uiaView{items: []uiaItem{{key: key, enabled: true}}})
	if code := uiaInvoke(child); code != uiaEElementUnavailable || count != 1 {
		t.Fatalf("stale Invoke %#x, queued %d", code, count)
	}
}
