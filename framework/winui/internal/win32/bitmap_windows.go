package win32

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Procedure bindings only. Each surface owns its DC and selected bitmap.
var (
	gdi          = windows.NewLazySystemDLL("gdi32.dll")
	createDC     = gdi.NewProc("CreateCompatibleDC")
	createDIB    = gdi.NewProc("CreateDIBSection")
	createBitmap = gdi.NewProc("CreateCompatibleBitmap")
	selectObject = gdi.NewProc("SelectObject")
	deleteObject = gdi.NewProc("DeleteObject")
	deleteDC     = gdi.NewProc("DeleteDC")
	bitBlt       = gdi.NewProc("BitBlt")
	flush        = gdi.NewProc("GdiFlush")
	alphaBlend   = windows.NewLazySystemDLL("msimg32.dll").NewProc("AlphaBlend")
)

type bitmapInfoHeader struct {
	size                    uint32
	width, height           int32
	planes, bits            uint16
	compression, imageBytes uint32
	ppmX, ppmY              int32
	used, colors            uint32
}

// Surface owns a memory DC on its creating UI thread. Do not copy a live
// surface. Close it before the thread exits. The zero value is closed.
type Surface struct {
	dc, bitmap, original uintptr
	width, height        int32
	pixels               []uint32
}

func NewSurface(target uintptr, w, h int32, dib bool) *Surface {
	// Validate before converting the pixel count to int, especially on 386.
	if w <= 0 || h <= 0 || int64(w)*int64(h) > (1<<31-1)/4 {
		return nil
	}
	dc, _, _ := createDC.Call(target)
	if dc == 0 {
		return nil
	}
	var bitmap uintptr
	var data unsafe.Pointer
	if dib {
		hdr := bitmapInfoHeader{width: w, height: -h, planes: 1, bits: 32}
		hdr.size = uint32(unsafe.Sizeof(hdr))
		bitmap, _, _ = createDIB.Call(target, uintptr(unsafe.Pointer(&hdr)), 0, uintptr(unsafe.Pointer(&data)), 0, 0)
	} else {
		bitmap, _, _ = createBitmap.Call(target, uintptr(w), uintptr(h))
	}
	if bitmap == 0 || dib && data == nil {
		if bitmap != 0 {
			deleteObject.Call(bitmap)
		}
		deleteDC.Call(dc)
		return nil
	}
	old, _, _ := selectObject.Call(dc, bitmap)
	if old == 0 || old == ^uintptr(0) {
		deleteObject.Call(bitmap)
		deleteDC.Call(dc)
		return nil
	}
	s := &Surface{dc: dc, bitmap: bitmap, original: old, width: w, height: h}
	if dib {
		s.pixels = unsafe.Slice((*uint32)(data), int(w)*int(h))
	}
	return s
}

func (s *Surface) DC() uintptr     { return s.dc }
func (s *Surface) Bitmap() uintptr { return s.bitmap }
func (s *Surface) Width() int32    { return s.width }
func (s *Surface) Height() int32   { return s.height }

// Pixels borrows top-down BGRA storage until Close. Call Flush between
// GDI writes and CPU access. Compatible bitmaps have no CPU view.
func (s *Surface) Pixels() []uint32 { return s.pixels }

func (s *Surface) Close() {
	if s == nil || s.dc == 0 {
		return
	}
	selectObject.Call(s.dc, s.original)
	deleteObject.Call(s.bitmap)
	deleteDC.Call(s.dc)
	*s = Surface{}
}

func Flush() { flush.Call() }

// Copy the dirty area through the original BeginPaint DC and its clip region.
func (s *Surface) Present(target uintptr, dirty Rect) bool {
	if dirty.Right <= dirty.Left || dirty.Bottom <= dirty.Top {
		return true
	}
	if s == nil || s.dc == 0 || target == 0 {
		return false
	}
	const srcCopy = 0x00CC0020
	x, y := uintptr(dirty.Left), uintptr(dirty.Top)
	ok, _, _ := bitBlt.Call(target, x, y, uintptr(dirty.Right-dirty.Left), uintptr(dirty.Bottom-dirty.Top), s.dc, x, y, srcCopy)
	return ok != 0
}

func (s *Surface) Blend(target uintptr, at Point, w, h int32) bool {
	if !BlendImage(s, target, at, w, h) {
		return false
	}
	Flush()
	return true
}

// BlendImage leaves GDI batching intact for immutable source bitmaps.
// Flush before a subsequent CPU read or write of either bitmap.
func BlendImage(s *Surface, target uintptr, at Point, w, h int32) bool {
	if s == nil || s.dc == 0 || target == 0 || w <= 0 || h <= 0 || w > s.width || h > s.height || alphaBlend.Find() != nil {
		return false
	}
	// AC_SRC_OVER, SourceConstantAlpha=255, AC_SRC_ALPHA.
	const blend = 255<<16 | 1<<24
	ok, _, _ := alphaBlend.Call(target, uintptr(at.X), uintptr(at.Y), uintptr(w), uintptr(h), s.dc, 0, 0, uintptr(w), uintptr(h), blend)
	return ok != 0
}

// BlendStretch draws a source sub-rectangle (0,0,srcW,srcH) scaled to dst
// with per-pixel source alpha. It has the same premultiplied Blend contract as
// BlendImage and is intended for a single premultiplied 1x1 pixel source.
func BlendStretch(s *Surface, target uintptr, dst Rect, srcW, srcH int32) bool {
	if s == nil || s.dc == 0 || target == 0 || srcW <= 0 || srcH <= 0 || srcW > s.width || srcH > s.height ||
		dst.Right <= dst.Left || dst.Bottom <= dst.Top || alphaBlend.Find() != nil {
		return false
	}
	const blend = 255<<16 | 1<<24
	ok, _, _ := alphaBlend.Call(target, uintptr(dst.Left), uintptr(dst.Top),
		uintptr(dst.Right-dst.Left), uintptr(dst.Bottom-dst.Top), s.dc, 0, 0, uintptr(srcW), uintptr(srcH), blend)
	return ok != 0
}
