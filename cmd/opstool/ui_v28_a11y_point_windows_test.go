package main

// ui_v28_a11y_point_windows_test.go · day-v28 D17: 实验 UIA 的屏幕坐标与命中（ElementProviderFromPoint）。
//
// uiaPoint 扫描白名单 items.bounds：点在节点内→返回该 child；点在 view.bounds 内但非节点→root；
// 点在外→root（root 无命中可空）。Bounds 与命中同一坐标系。真实外部屏幕移动/最小化坐标需前台(PARTIAL)。

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func d28PointCall(root *uiaWindowProvider, x, y float64) (name string, ok bool) {
	var hit *uiaInterface
	this := uintptr(unsafe.Pointer(&root.fragmentRoot))
	point := uiaFragmentRootTable[3]
	xb, yb := uint64(0), uint64(0)
	xb = mathFloat64bits(x)
	yb = mathFloat64bits(y)
	var hr uintptr
	if unsafe.Sizeof(uintptr(0)) == 4 {
		hr, _, _ = syscall.SyscallN(point, this, uintptr(uint32(xb)), uintptr(xb>>32), uintptr(uint32(yb)), uintptr(yb>>32), uintptr(unsafe.Pointer(&hit)))
	} else {
		hr, _, _ = syscall.SyscallN(point, this, uintptr(xb), uintptr(yb), uintptr(unsafe.Pointer(&hit)))
	}
	if hr != uiaSOK || hit == nil {
		return "", false
	}
	defer uiaRelease(hit)
	it, ok := hit.object.item()
	return it.name, ok
}

func TestD28UiaPointMultiItem(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "386" {
		t.Skip("UIA point ABI windows-only")
	}
	root := newUIARoot(1)
	defer uiaRelease(&root.simple)
	root.window.publish(&uiaView{
		bounds: [4]float64{0, 0, 1000, 700},
		items: []uiaItem{
			{name: "TabA", bounds: [4]float64{10, 10, 80, 26}},
			{name: "执行查询", bounds: [4]float64{800, 600, 100, 30}},
		},
	})
	// 点 TabA 中心 → TabA
	if n, ok := d28PointCall(root, 50, 23); !ok || n != "TabA" {
		t.Fatalf("point in TabA -> %q ok=%v", n, ok)
	}
	// 点 执行查询 中心 → 执行查询
	if n, ok := d28PointCall(root, 850, 615); !ok || n != "执行查询" {
		t.Fatalf("point in 执行查询 -> %q ok=%v", n, ok)
	}
	// 点在 view 内但非节点 → root（窗口名）
	if n, ok := d28PointCall(root, 500, 350); !ok || n != a11yWindowName {
		t.Fatalf("point empty view area -> %q ok=%v (want root %q)", n, ok, a11yWindowName)
	}
	// 点在外 → 无命中/空
	if n, ok := d28PointCall(root, 5000, 5000); ok && n != "" {
		t.Fatalf("outside point returned node %q", n)
	}
}

func mathFloat64bits(f float64) uint64 { return *(*uint64)(unsafe.Pointer(&f)) }

