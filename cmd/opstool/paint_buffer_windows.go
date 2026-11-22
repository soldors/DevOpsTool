package main

import "github.com/twgh/xcgui/wapi"

var (
	createCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	createCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	deleteDC               = gdi32.NewProc("DeleteDC")
	bitBlt                 = gdi32.NewProc("BitBlt")
)

const sourceCopy = 0x00CC0020

// paintBuffer keeps the complete frame off screen until it is ready to present.
type paintBuffer struct {
	dc, bitmap, original uintptr
	width, height        int32
}

func (b *paintBuffer) prepare(target uintptr, width, height int32) bool {
	if width <= 0 || height <= 0 {
		return false
	}
	if b.dc != 0 && b.width >= width && b.height >= height {
		return true
	}
	dc, _, _ := createCompatibleDC.Call(target)
	if dc == 0 {
		return false
	}
	bitmap, _, _ := createCompatibleBitmap.Call(target, uintptr(width), uintptr(height))
	if bitmap == 0 {
		deleteDC.Call(dc)
		return false
	}
	original, _, _ := selectObject.Call(dc, bitmap)
	if original == 0 || original == ^uintptr(0) {
		deleteObject.Call(bitmap)
		deleteDC.Call(dc)
		return false
	}
	b.release()
	*b = paintBuffer{dc: dc, bitmap: bitmap, original: original, width: width, height: height}
	return true
}

func (b *paintBuffer) present(target uintptr, dirty wapi.RECT) bool {
	width, height := dirty.Right-dirty.Left, dirty.Bottom-dirty.Top
	if width <= 0 || height <= 0 {
		return true
	}
	// Use the BeginPaint destination so the system's update and child-window
	// clipping still apply to the copy.
	ok, _, _ := bitBlt.Call(target, uintptr(dirty.Left), uintptr(dirty.Top), uintptr(width), uintptr(height),
		b.dc, uintptr(dirty.Left), uintptr(dirty.Top), sourceCopy)
	return ok != 0
}

func (b *paintBuffer) release() {
	if b.dc != 0 {
		selectObject.Call(b.dc, b.original)
		deleteObject.Call(b.bitmap)
		deleteDC.Call(b.dc)
		*b = paintBuffer{}
	}
}
