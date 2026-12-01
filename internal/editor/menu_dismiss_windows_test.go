package editor

import "testing"

func TestDismissesNativeMenuMessages(t *testing.T) {
	for _, msg := range []uintptr{0x0007, 0x0201, 0x0204, 0x0207, 0x020A} {
		if !dismissesNativeMenu(msg) {
			t.Fatalf("message 0x%04X must dismiss the context menu", msg)
		}
	}
	for _, msg := range []uintptr{0x0002, 0x0008, 0x0100, 0x0200, 0x0202} {
		if dismissesNativeMenu(msg) {
			t.Fatalf("message 0x%04X must pass through without dismissing", msg)
		}
	}
}
