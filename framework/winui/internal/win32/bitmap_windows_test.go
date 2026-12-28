package win32

import (
	"testing"
	"unsafe"
)

// Fixed-width Win32 ABI on both amd64 and 386.
func TestGDIABI(t *testing.T) {
	var h bitmapInfoHeader
	if unsafe.Sizeof(h) != 40 || unsafe.Offsetof(h.bits) != 14 || unsafe.Offsetof(h.compression) != 16 || unsafe.Offsetof(h.colors) != 36 {
		t.Fatalf("unexpected BITMAPINFOHEADER layout: size=%d", unsafe.Sizeof(h))
	}
	if unsafe.Sizeof(Rect{}) != 16 || unsafe.Sizeof(Point{}) != 8 || unsafe.Sizeof(COLORREF(0)) != 4 {
		t.Fatal("Win32 coordinate or color size changed")
	}
}
