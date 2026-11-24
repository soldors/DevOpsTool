//go:build windows && amd64

package main

import (
	"testing"
	"unsafe"
)

func TestD20VariantCopyAlignment(t *testing.T) {
	var storage [2]u20Variant
	value := u20VariantBool(true)
	arg := u20AlignedVariantCopy(&storage, &value)
	if uintptr(unsafe.Pointer(arg))%16 != 0 || *arg != value {
		t.Fatalf("bad VARIANT copy at %p: %+v", arg, *arg)
	}
}
