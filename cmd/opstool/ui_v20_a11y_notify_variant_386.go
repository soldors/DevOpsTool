//go:build windows && 386

package main

// ui_v20_a11y_notify_variant_386.go · day-v20 D1: x86 VARIANT layout for Uia raise calls.
// Native sizeof(VARIANT)=16 on x86 (checks/D1-ref-x86.log): vt(+3 reserved u16)=8, union=8.
// The union must be 8 bytes, so it is two uint32 (not one uintptr which is only 4 on 386).
// VARIANT is passed BY VALUE (16-byte struct pushed on stack) — the ABI fix vs day-v19.

import "unsafe"

const (
	u20VariantSize = 16
	u20VariantTrue = -1 // VARIANT_TRUE
)

type u20Variant struct {
	vt       uint16
	reserved [3]uint16
	value    [2]uint32 // 8-byte union on x86
}

func u20VariantZero() u20Variant { return u20Variant{} }

func u20VariantBool(v bool) u20Variant {
	out := u20VariantZero()
	out.vt = 11 // VT_BOOL
	if v {
		out.value[0] = 0x0000FFFF // VARIANT_TRUE(-1) low 16 bits
	}
	return out
}

func u20VariantBSTR(b uintptr) u20Variant {
	out := u20VariantZero()
	out.vt = 8               // VT_BSTR
	out.value[0] = uint32(b) // 32-bit pointer on x86
	return out
}

func u20VariantLayout() (size int, boolOff int, bstrOff int) {
	return int(unsafe.Sizeof(u20Variant{})), int(unsafe.Offsetof(u20Variant{}.value)), int(unsafe.Offsetof(u20Variant{}.value))
}
