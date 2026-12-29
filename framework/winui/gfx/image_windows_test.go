package gfx

import (
	"image"
	"image/color"
	"runtime"
	"testing"

	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

func TestImagePremulBlendAndNoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	src := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	src.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 0})
	src.SetNRGBA(1, 0, color.NRGBA{R: 255, A: 128})
	src.SetNRGBA(2, 0, color.NRGBA{G: 255, A: 128})
	src.SetNRGBA(3, 0, color.NRGBA{B: 255, A: 255})
	src.SetNRGBA(1, 1, color.NRGBA{R: 128, G: 64, B: 32, A: 64})
	img, err := NewImage(src)
	if err != nil || img.Width() != 4 || img.Height() != 2 {
		t.Fatalf("NewImage: %v %dx%d", err, img.Width(), img.Height())
	}
	dst := NewDIB(0, 4, 2)
	if dst == nil {
		t.Fatal("image DIB")
	}
	defer dst.Close()
	bg := Color(0x203040)
	win32.Fill(dst.DC(), Rect{Right: 4, Bottom: 2}, bg.ColorRef())
	Flush()
	if !img.Draw(dst.DC(), Rect{Right: 4, Bottom: 2}) {
		t.Fatal("Image.Draw failed")
	}
	Flush()
	want := []uint32{0x00203040, 0x80901820, 0x80109820, 0xff0000ff, 0x00203040, 0x40383438, 0x00203040, 0x00203040}
	for i, w := range want {
		if got := dst.Pixels()[i]; got != w {
			t.Fatalf("pixel %d = %08x, want %08x", i, got, w)
		}
	}
	img.Close()
	if img.Width() != 0 || img.Height() != 0 || img.Draw(dst.DC(), Rect{Right: 1, Bottom: 1}) {
		t.Fatal("closed Image still usable")
	}
	if _, err := NewImage(nil); err == nil {
		t.Fatal("nil image accepted")
	}
	if _, err := NewImage(image.NewNRGBA(image.Rect(0, 0, 0, 0))); err == nil {
		t.Fatal("empty image accepted")
	}

	get := windows.NewLazySystemDLL("user32.dll").NewProc("GetGuiResources")
	before, _, _ := get.Call(^uintptr(0), 0)
	for range 30 {
		im, err := NewImage(src)
		if err != nil {
			t.Fatal(err)
		}
		if !im.Draw(dst.DC(), Rect{Right: 4, Bottom: 2}) {
			t.Fatal("repeat draw")
		}
		im.Close()
	}
	after, _, _ := get.Call(^uintptr(0), 0)
	t.Logf("30 image create/draw/close: GDI %d -> %d", before, after)
	if before == 0 || after == 0 || after > before {
		t.Fatalf("GDI growth: %d -> %d", before, after)
	}
}
