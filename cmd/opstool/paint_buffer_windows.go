package main

import (
	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
)

var (
	createCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
)

const sourceCopy = 0x00CC0020

// paintBuffer keeps the complete frame off screen until it is ready to present.
type paintBuffer struct {
	dc, bitmap    uintptr
	surface       *gfx.Surface
	width, height int32
}

func wrapSurface(s *gfx.Surface) paintBuffer {
	return paintBuffer{surface: s, dc: s.DC(), bitmap: s.Bitmap(), width: s.Width(), height: s.Height()}
}

func (b *paintBuffer) prepare(target uintptr, width, height int32) bool {
	if width <= 0 || height <= 0 {
		return false
	}
	if b.dc != 0 && b.width >= width && b.height >= height {
		return true
	}
	next := gfx.NewCompatible(target, width, height)
	if next == nil {
		return false
	}
	b.release()
	*b = wrapSurface(next)
	return true
}

func (b *paintBuffer) present(target uintptr, dirty wapi.RECT) bool {
	return b.surface.Present(target, gfx.Rect(dirty))
}

func (b *paintBuffer) release() {
	b.surface.Close()
	*b = paintBuffer{}
}
