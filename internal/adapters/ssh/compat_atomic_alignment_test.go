package ssh

import (
	"testing"
	"unsafe"
)

func TestCompatAtomic64FieldAlignment(t *testing.T) {
	var rt tunnelRuntime
	for name, off := range map[string]uintptr{
		"active":   unsafe.Offsetof(rt.active),
		"bytesIn":  unsafe.Offsetof(rt.bytesIn),
		"bytesOut": unsafe.Offsetof(rt.bytesOut),
	} {
		if off%8 != 0 {
			t.Fatalf("tunnelRuntime.%s offset=%d not 8-byte aligned", name, off)
		}
	}
}
