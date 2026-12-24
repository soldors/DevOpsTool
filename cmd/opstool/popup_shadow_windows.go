package main

import (
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

// Floating surfaces need a transparent exterior, unlike the dimmed modal backdrop.
// Evaluate the falloff only around the edges, leaving the card interior untouched.
func floatingShadow(w, h, pad, radius int32, dark bool) []byte {
	mask := make([]byte, int(w*h))
	card := box(pad, pad, w-2*pad, h-2*pad)
	peak := float64(25)
	if dark {
		peak = 82
	}
	eval := func(x, y int32) {
		dist := sdfRoundedRectDistance(card, float64(x)+0.5, float64(y)+0.5, radius)
		if dist <= 0 {
			return
		}
		falloff := 1 - dist/float64(pad)
		if falloff > 0 {
			mask[y*w+x] = byte(peak*falloff*falloff*falloff + 0.5)
		}
	}
	// Only the outer shadow band can have non-zero alpha: full-width top/bottom
	// corner rows and the left/right columns of the middle rows. Skip the
	// card interior entirely instead of walking every pixel of every row.
	for y := int32(0); y < h; y++ {
		if y < card.Top+radius || y >= card.Bottom-radius {
			for x := int32(0); x < w; x++ {
				eval(x, y)
			}
			continue
		}
		for x := int32(0); x < card.Left; x++ {
			eval(x, y)
		}
		for x := card.Right; x < w; x++ {
			eval(x, y)
		}
	}
	return mask
}

func (d *nativeWindow) floatingShadowColor() uint32 {
	if d.app.theme.dark {
		return themeShadow
	}
	return themeSlate900
}

func (d *nativeWindow) paintFloatingShadow(dc uintptr, r wapi.RECT, radius int32) {
	if blockedRect(r) {
		return
	}
	pad := d.px(12)
	w, h := r.Right-r.Left+2*pad, r.Bottom-r.Top+2*pad
	sdfComposite(dc, r.Left-pad, r.Top-pad, floatingShadow(w, h, pad, radius, d.app.theme.dark), w, h, d.floatingShadowColor())
}

// A rounded window region clips anything painted outside the menu. A transparent,
// nonactivating owned window follows the menu lifetime and never takes input.
func (d *nativeWindow) showMenuShadow(owner uintptr) uintptr {
	return d.showFloatingShadow(owner, d.px(RadiusMenu))
}
func (d *nativeWindow) showFloatingShadow(owner uintptr, radius int32) uintptr {
	var r wapi.RECT
	if owner == 0 || !wapi.GetWindowRect(owner, &r) || blockedRect(r) {
		return 0
	}
	pad := d.px(12)
	w, h := r.Right-r.Left+2*pad, r.Bottom-r.Top+2*pad
	const layeredNoInput = 0x00080000 | 0x08000000 | 0x00000020 | 0x00000080
	hwnd := wapi.CreateWindowEx(layeredNoInput, "STATIC", "", 0x80000000, r.Left-pad, r.Top-pad, w, h, owner, 0, d.instance, 0)
	if hwnd == 0 {
		return 0
	}
	buf := popupBackBuffer(hwnd, w, h)
	if buf == nil {
		procDestroyWindow.Call(hwnd)
		return 0
	}
	dst := wapi.POINT{X: r.Left - pad, Y: r.Top - pad}
	size := settingsSize{CX: w, CY: h}
	src := wapi.POINT{}
	blend := settingsBlend{SourceConstantAlpha: 255, AlphaFormat: 1}
	pixels := popupPixels(buf)
	c := d.floatingShadowColor()
	for i, v := range floatingShadow(w, h, pad, radius, d.app.theme.dark) {
		a := uint32(v)
		pixels[i] = a<<24 | ((c>>16&255)*a/255)<<16 | ((c>>8&255)*a/255)<<8 | (c&255)*a/255
	}
	ok, _, _ := settingsUpdateULW.Call(hwnd, 0, uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&size)), buf.mem, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	releasePopupBuffer(hwnd)
	if ok == 0 {
		procDestroyWindow.Call(hwnd)
		return 0
	}
	showWindowNative.Call(hwnd, 4) // SW_SHOWNOACTIVATE
	return hwnd
}
