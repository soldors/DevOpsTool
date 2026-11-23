package main

import (
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestV1007HandleGetObject(t *testing.T) {
	d := &nativeWindow{}
	const uiaRoot = uintptr(0xFFFFFFE7)
	const objClient = uintptr(0xFFFFFFFC)
	if d.handleGetObject(uiaRoot) {
		t.Fatal("default window opted into UIA")
	}
	d.setUIAExperimental(true)
	signExtendedRoot := int32(uiaRootObjectID)
	if d.handleGetObject(uintptr(signExtendedRoot)) != providerAvailable() ||
		d.handleGetObject(uiaRoot) != providerAvailable() {
		t.Fatal("the 32-bit object ID should match with or without sign extension")
	}
	if d.handleGetObject(objClient) || d.handleGetObject(12345) || (*nativeWindow)(nil).handleGetObject(uiaRoot) {
		t.Fatal("non-UIA requests or nil windows must use the default path")
	}
}

func TestV1007NativeProviderABI(t *testing.T) {
	root := newUIARoot(1)
	defer uiaRelease(&root.simple)
	this := uintptr(unsafe.Pointer(&root.simple))
	var result *uiaInterface
	h, _, _ := syscall.SyscallN(uiaSimpleTable[0], this, uintptr(unsafe.Pointer(&uiaRawElementProviderIID)), uintptr(unsafe.Pointer(&result)))
	if uint32(h) != uiaSOK || result != &root.simple {
		t.Fatalf("QueryInterface returned %#x, %p", h, result)
	}
	h, _, _ = syscall.SyscallN(uiaSimpleTable[2], this)
	if h != 1 {
		t.Fatalf("Release returned %d, want 1", h)
	}
	unsupported := windows.GUID{Data1: 1}
	h, _, _ = syscall.SyscallN(uiaSimpleTable[0], this, uintptr(unsafe.Pointer(&unsupported)), uintptr(unsafe.Pointer(&result)))
	if uint32(h) != uiaENoInterface || result != nil {
		t.Fatalf("unsupported QueryInterface returned %#x, %p", h, result)
	}
	var v uiaVariant
	h, _, _ = syscall.SyscallN(uiaSimpleTable[5], this, uiaControlType, uintptr(unsafe.Pointer(&v)))
	if uint32(h) != uiaSOK || v.kind != variantI4 || v.value[0] != uiaWindowControl {
		t.Fatalf("ControlType returned %#x, %+v", h, v)
	}
	root.window.hwnd.Store(0) // A client may still own a reference after teardown.
	h, _, _ = syscall.SyscallN(uiaSimpleTable[5], this, uiaControlType, uintptr(unsafe.Pointer(&v)))
	if uint32(h) != uiaEElementUnavailable || v != (uiaVariant{}) {
		t.Fatalf("detached provider returned %#x, %+v", h, v)
	}
}
