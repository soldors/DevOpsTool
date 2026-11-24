//go:build windows && 386

package main

// ui_v20_a11y_notify_call_386.go · day-v20 D1: x86 by-value VARIANT call via syscall.SyscallN.
//
// Win32 stdcall pushes the 16-byte VARIANTs BY VALUE on the stack (right-to-left). Go's
// syscall.SyscallN pushes each uintptr argument as 4 bytes right-to-left, so passing the two
// VARIANTs as 4+4 dwords reproduces the by-value ABI exactly — no assembly trampoline needed.
// Argument order (pushed R->L) => SyscallN order: provider, prop, old[0..3], new[0..3].

import "unsafe"

func u20RaisePropertyVariant(provider, prop uintptr, oldV, newV *u20Variant) (uintptr, uintptr) {
	if u20RaiseProp.Find() != nil {
		return u20EInvalidArg, 0
	}
	o := (*[4]uint32)(unsafe.Pointer(oldV))
	n := (*[4]uint32)(unsafe.Pointer(newV))
	hr, _, _ := u20RaiseProp.Call(provider, prop,
		uintptr(o[0]), uintptr(o[1]), uintptr(o[2]), uintptr(o[3]),
		uintptr(n[0]), uintptr(n[1]), uintptr(n[2]), uintptr(n[3]))
	return hr, 0
}


