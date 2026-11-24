//go:build windows && amd64

package main

// ui_v20_a11y_notify_variant_amd64.go · day-v20 D1: x64 VARIANT layout for Uia raise calls.
// Confirmed against the SDK header + native reference (checks/D1-ref-x64.log): sizeof(VARIANT)=24,
// offset of boolVal/bstrVal = 8, VARIANT_TRUE = -1. VARIANT is passed BY VALUE to the API.

import "unsafe"

const (
	u20VariantSize = 24
	u20VariantTrue = -1 // VARIANT_TRUE
)

// u20Variant mirrors the Win32 VARIANT on x64 (24 bytes): vt(+3 reserved u16)=8, union=16.
type u20Variant struct {
	vt       uint16
	reserved [3]uint16
	// union (16 bytes). We use boolVal/bstrVal/ptrVal aliases via value[0]/[1].
	value    [2]uintptr
}

func u20VariantZero() u20Variant { return u20Variant{} }

func u20VariantBool(v bool) u20Variant {
	out := u20VariantZero()
	out.vt = 11 // VT_BOOL
	if v {
		// low 16 bits of union = VARIANT_TRUE (-1)
		out.value[0] = uintptr(uint16(0xFFFF))
	}
	return out
}

func u20VariantBSTR(b uintptr) u20Variant {
	out := u20VariantZero()
	out.vt = 8 // VT_BSTR
	out.value[0] = b
	return out
}

// u20VariantLayout asserts the layout matches the native reference (called from tests).
func u20VariantLayout() (size int, boolOff int, bstrOff int) {
	return int(unsafe.Sizeof(u20Variant{})), int(unsafe.Offsetof(u20Variant{}.value)), int(unsafe.Offsetof(u20Variant{}.value))
}
