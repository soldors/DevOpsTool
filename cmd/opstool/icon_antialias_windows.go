package main

import (
	"runtime"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

var (
	createIconDIB = gdi32.NewProc("CreateDIBSection")
	flushIconGDI  = gdi32.NewProc("GdiFlush")
	blendIconDIB  = windows.NewLazySystemDLL("msimg32.dll").NewProc("AlphaBlend")
)

const (
	iconSampleScale = 4
	iconCacheLimit  = 128
	// AC_SRC_OVER, source constant alpha 255 and AC_SRC_ALPHA.
	iconBlendMode = 0x01ff0000
)

type iconShape uint8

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
	// 模块图标占用 shapeModuleBase + 模块序号（1–5）区间，其余图标排在其后。
	// 以下为 SFTP 抽屉图标：24 网格映射到 16 逻辑像素，1.5 圆头描边。
	shapeArrowUp  iconShape = shapeModuleBase + 6  // 上级目录
	shapeDownload iconShape = shapeModuleBase + 7  // 行内下载
	shapeUpload   iconShape = shapeModuleBase + 8  // 上传文件
	shapeLink     iconShape = shapeModuleBase + 9  // 跟随终端目录
	shapeEye      iconShape = shapeModuleBase + 10 // 显示隐藏文件
	shapeEyeOff   iconShape = shapeModuleBase + 11 // 隐藏隐藏文件
	shapeFolderUp iconShape = shapeModuleBase + 12 // 列表「..」上级目录项
	shapeSymlink  iconShape = shapeModuleBase + 13 // 指向目录的软链标记
)

type iconBitmapKey struct {
	shape iconShape
	edge  int32
	color uint32
}

type iconBitmapHeader struct {
	size          uint32
	width, height int32
	planes, bits  uint16
	compression   uint32
	imageBytes    uint32
	ppmX, ppmY    int32
	used, colors  uint32
}

func newIconBitmap(target uintptr, edge int32) (paintBuffer, []uint32, bool) {
	if image, pixels, ok := newIconBitmapOnce(target, edge); ok {
		return image, pixels, true
	}
	releaseAllPopupBuffers()
	runtime.GC() // 触发测试窗口 finalizer，回收其字体/图标 GDI 句柄后再重试。
	return newIconBitmapOnce(target, edge)
}

func newIconBitmapOnce(target uintptr, edge int32) (paintBuffer, []uint32, bool) {
	dc, _, _ := createCompatibleDC.Call(target)
	if dc == 0 {
		return paintBuffer{}, nil, false
	}
	info := iconBitmapHeader{width: edge, height: -edge, planes: 1, bits: 32}
	info.size = uint32(unsafe.Sizeof(info))
	var data unsafe.Pointer
	bitmap, _, _ := createIconDIB.Call(target, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&data)), 0, 0)
	if bitmap == 0 || data == nil {
		if bitmap != 0 {
			deleteObject.Call(bitmap)
		}
		deleteDC.Call(dc)
		return paintBuffer{}, nil, false
	}
	original, _, _ := selectObject.Call(dc, bitmap)
	if original == 0 || original == ^uintptr(0) {
		deleteObject.Call(bitmap)
		deleteDC.Call(dc)
		return paintBuffer{}, nil, false
	}
	return paintBuffer{dc: dc, bitmap: bitmap, original: original, width: edge, height: edge},
		unsafe.Slice((*uint32)(data), int(edge*edge)), true
}

// paintIcon rasterizes a white coverage mask at four times the target
// resolution. The cached alpha bitmap can then be painted over any theme color.
func (p nativePainter) paintIcon(dc uintptr, r wapi.RECT, shape iconShape, color uint32, mask func(uintptr, wapi.RECT, uint32)) {
	edge := min(r.Right-r.Left, r.Bottom-r.Top)
	if dc == 0 || edge <= 0 {
		return
	}
	if p.iconBitmaps != nil && edge <= 64 && blendIconDIB.Find() == nil {
		key := iconBitmapKey{shape, edge, color}
		image, cached := p.iconBitmaps[key]
		if !cached {
			if len(p.iconBitmaps) >= iconCacheLimit {
				p.releaseIconBitmaps()
			}
			image, cached = p.rasterizeIcon(dc, edge, color, mask)
			if cached {
				p.iconBitmaps[key] = image
			}
		}
		if cached {
			square := centeredSquare(r, edge)
			ok, _, _ := blendIconDIB.Call(dc, uintptr(square.Left), uintptr(square.Top), uintptr(edge), uintptr(edge),
				image.dc, 0, 0, uintptr(edge), uintptr(edge), iconBlendMode)
			if ok != 0 {
				return
			}
		}
	}
	mask(dc, r, color)
}

func (p nativePainter) rasterizeIcon(target uintptr, edge int32, color uint32, mask func(uintptr, wapi.RECT, uint32)) (paintBuffer, bool) {
	sampleEdge := edge * iconSampleScale
	sample, source, ok := newIconBitmap(target, sampleEdge)
	if !ok {
		return paintBuffer{}, false
	}
	defer sample.release()
	p.fillRect(sample.dc, box(0, 0, sampleEdge, sampleEdge), themeShadow)
	mask(sample.dc, box(0, 0, sampleEdge, sampleEdge), themeWhite)
	flushIconGDI.Call()

	output, pixels, ok := newIconBitmap(target, edge)
	if !ok {
		return paintBuffer{}, false
	}
	const samples = iconSampleScale * iconSampleScale
	red, green, blue := (color>>16)&255, (color>>8)&255, color&255
	for y := range edge {
		for x := range edge {
			var coverage uint32
			for row := range int32(iconSampleScale) {
				start := (y*iconSampleScale+row)*sampleEdge + x*iconSampleScale
				for _, pixel := range source[start : start+iconSampleScale] {
					coverage += pixel & 255
				}
			}
			a := (coverage + samples/2) / samples
			pixels[y*edge+x] = a<<24 | ((red*a+127)/255)<<16 | ((green*a+127)/255)<<8 | (blue*a+127)/255
		}
	}
	return output, true
}

func (p nativePainter) releaseIconBitmaps() {
	for _, bitmap := range p.iconBitmaps {
		bitmap.release()
	}
	clear(p.iconBitmaps)
}
