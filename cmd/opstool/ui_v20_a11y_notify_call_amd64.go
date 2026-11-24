//go:build windows && amd64

package main

// ui_v20_a11y_notify_call_amd64.go · day-v20 D1: x64 by-value VARIANT call.
// Win64 passes structs >8 bytes by reference to a caller-allocated copy, which is exactly a pointer
// to the VARIANT. So a 4-arg call with &old,&new matches the by-value signature (verified vs
// checks/D1-ref-x64.log: raise_bool_hr/raise_name_hr = S_OK). Return (hr, errno).

import "unsafe"

func u20RaisePropertyVariant(provider, prop uintptr, oldV, newV *u20Variant) (uintptr, uintptr) {
	hr, _, _ := u20RaiseProp.Call(provider, prop, uintptr(unsafe.Pointer(oldV)), uintptr(unsafe.Pointer(newV)))
	return hr, 0
}

