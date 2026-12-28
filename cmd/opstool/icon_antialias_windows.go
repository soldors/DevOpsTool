package main

import (
	"runtime"

	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

var (
	flushIconGDI = gdi32.NewProc("GdiFlush")
	blendIconDIB = windows.NewLazySystemDLL("msimg32.dll").NewProc("AlphaBlend")
)

const (
	// AC_SRC_OVER, source constant alpha 255 and AC_SRC_ALPHA.
	iconBlendMode = 0x01ff0000
)

type iconShape = gfx.IconID

const (
	shapeSettings iconShape = iota
	shapeSun
	shapeMoon
	shapeDatabase
	shapeTable
	shapeFile
	shapePlay
	shapeStop
	shapeSortUp
	shapeSortDown
	shapeExport
	shapeDetail
	shapeSearch
	shapeBrandBadge
	shapeBrandPrompt
	shapeCaptionMin
	shapeCaptionMax
	shapeCaptionRestore
	shapeCaptionClose
	shapePlus
	shapeChevronRight
	shapeChevronDown
	shapeRefresh
	shapeSuccessBadge
	shapeSuccessCheck
	shapeModuleBase
	// Keep the module range separate from the drawer icons as modules are added.
	shapeDrawerBase = shapeModuleBase + iconShape(len(moduleOrder))
)

const (
	shapeArrowUp iconShape = shapeDrawerBase + iota
	shapeDownload
	shapeUpload
	shapeLink
	shapeEye
	shapeEyeOff
	shapeFolderUp
	shapeSymlink
)

func newIconBitmap(target uintptr, edge int32) (paintBuffer, []uint32, bool) {
	if image, pixels, ok := newIconBitmapOnce(target, edge); ok {
		return image, pixels, true
	}
	releaseAllPopupBuffers()
	runtime.GC() // 触发测试窗口 finalizer，回收其字体/图标 GDI 句柄后再重试。
	return newIconBitmapOnce(target, edge)
}

func newIconBitmapOnce(target uintptr, edge int32) (paintBuffer, []uint32, bool) {
	s := gfx.NewDIB(target, edge, edge)
	if s == nil {
		return paintBuffer{}, nil, false
	}
	return wrapSurface(s), s.Pixels(), true
}

func recoverIconMemory() {
	releaseAllPopupBuffers()
	runtime.GC()
}

func (p nativePainter) paintIcon(dc uintptr, r wapi.RECT, shape iconShape, color uint32, mask func(uintptr, wapi.RECT, uint32)) {
	p.iconBitmaps.Draw(dc, gfx.Rect(r), shape, gfx.Color(color), func(target uintptr, b gfx.Rect, ink gfx.Color) {
		mask(target, wapi.RECT(b), uint32(ink))
	})
}

func (p nativePainter) releaseIconBitmaps() { p.iconBitmaps.Close() }
