//go:build windows && amd64

package main

import "unsafe"

// The Windows x64 ABI requires 16-byte alignment for the caller's copy of a
// by-value aggregate. A VARIANT is 24 bytes with 8-byte Go alignment, so
// exactly one of two consecutive slots begins on a 16-byte boundary.
func u20AlignedVariantCopy(slots *[2]u20Variant, value *u20Variant) *u20Variant {
	slot := &slots[0]
	if uintptr(unsafe.Pointer(slot))%16 != 0 {
		slot = &slots[1]
	}
	*slot = *value
	return slot
}

func u20RaisePropertyVariant(provider, prop uintptr, oldV, newV *u20Variant) (uintptr, uintptr) {
	var oldSlots, newSlots [2]u20Variant
	oldArg := u20AlignedVariantCopy(&oldSlots, oldV)
	newArg := u20AlignedVariantCopy(&newSlots, newV)
	hr, _, _ := u20RaiseProp.Call(provider, prop, uintptr(unsafe.Pointer(oldArg)), uintptr(unsafe.Pointer(newArg)))
	return hr, 0
}
