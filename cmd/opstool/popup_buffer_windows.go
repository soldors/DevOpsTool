package main

// popup_buffer_windows.go · 悬浮弹窗通用离屏双缓冲与悬停去重。
//
// 目标：WM_PAINT 中先在持久复用的 32 位 DIB 内存 DC 内完成全部绘制，
// 再用一次 BitBlt 原子拷贝到屏幕，彻底消除逐帧分配与闪烁。

import (
	"sync"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

type popupBuffer struct {
	mem  uintptr
	bmp  uintptr
	bits uintptr
	old  uintptr
	w, h int32
}

var (
	popupBuffers sync.Map // hwnd -> *popupBuffer

	// GetDC/ReleaseDC 属于 user32（误放 gdi32 会在打开下拉时 panic 闪退）。
	popupGetDC           = user32.NewProc("GetDC")
	popupReleaseDC       = user32.NewProc("ReleaseDC")
	popupCreateDC        = gdi32.NewProc("CreateCompatibleDC")
	popupCreateDIB       = gdi32.NewProc("CreateDIBSection")
	popupSelectObj       = gdi32.NewProc("SelectObject")
	popupDeleteObj       = gdi32.NewProc("DeleteObject")
	popupDeleteDC        = gdi32.NewProc("DeleteDC")
	popupBitBlt          = gdi32.NewProc("BitBlt")
	popupInvalidate      = user32.NewProc("InvalidateRect")
	popupTrackMouseEvent = user32.NewProc("TrackMouseEvent")
	popupCreateRoundRgn  = gdi32.NewProc("CreateRoundRectRgn")
	popupSetWindowRgn    = user32.NewProc("SetWindowRgn")
)

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [3]uint32
}

type trackMouseEventData struct {
	CbSize      uint32
	DwFlags     uint32
	_           uint32
	HwndTrack   uintptr
	DwHoverTime uint32
	_           uint32
}

// popupBackBuffer 返回（必要时创建）指定弹窗尺寸的内存缓冲。
func popupBackBuffer(hwnd uintptr, w, h int32) *popupBuffer {
	if v, ok := popupBuffers.Load(hwnd); ok {
		buf := v.(*popupBuffer)
		if buf.w == w && buf.h == h {
			return buf
		}
		releasePopupBuffer(hwnd)
	}
	if w <= 0 || h <= 0 {
		return nil
	}
	screen, _, _ := popupGetDC.Call(0)
	if screen == 0 {
		return nil
	}
	defer popupReleaseDC.Call(0, screen)
	mem, _, _ := popupCreateDC.Call(0, screen, 0, 0)
	if mem == 0 {
		return nil
	}
	bi := bitmapInfo{}
	bi.Header.Size = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.Width = w
	bi.Header.Height = -h // 自上而下，避免坐标翻转
	bi.Header.Planes = 1
	bi.Header.BitCount = 32
	bi.Header.Compression = 0 // BI_RGB
	var bits uintptr
	// CreateDIBSection 需要 6 个参数：hdc, pbmi, usage, ppvBits, hSection, offset。
	bmp, _, _ := popupCreateDIB.Call(screen, uintptr(unsafe.Pointer(&bi)), 0,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 {
		popupDeleteDC.Call(mem)
		return nil
	}
	old, _, _ := popupSelectObj.Call(mem, bmp)
	buf := &popupBuffer{mem: mem, bmp: bmp, bits: bits, old: old, w: w, h: h}
	popupBuffers.Store(hwnd, buf)
	return buf
}

// releasePopupBuffer 释放某弹窗的离屏资源。
func releasePopupBuffer(hwnd uintptr) {
	v, ok := popupBuffers.Load(hwnd)
	if !ok {
		return
	}
	buf := v.(*popupBuffer)
	popupBuffers.Delete(hwnd)
	if buf.old != 0 {
		popupSelectObj.Call(buf.mem, buf.old)
	}
	if buf.bmp != 0 {
		popupDeleteObj.Call(buf.bmp)
	}
	if buf.mem != 0 {
		popupDeleteDC.Call(buf.mem)
	}
}

// popupPaintBuffered 在内存 DC 绘制后一次性 BitBlt 到窗口 DC。
func popupPaintBuffered(hwnd, hdc uintptr, w, h int32, draw func(memDC uintptr)) {
	buf := popupBackBuffer(hwnd, w, h)
	if buf == nil {
		draw(hdc)
		return
	}
	draw(buf.mem)
	popupBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), buf.mem, 0, 0, 0x00CC0020) // SRCCOPY
}

// invalidatePopup 以 bErase=false 局部失效，避免系统擦背景导致闪白。
func invalidatePopup(hwnd uintptr, rect *wapi.RECT) {
	if hwnd == 0 {
		return
	}
	popupInvalidate.Call(hwnd, uintptr(unsafe.Pointer(rect)), 0)
}

// trackPopupLeave 首次进入时请求 WM_MOUSELEAVE 通知。
func trackPopupLeave(hwnd uintptr) {
	tme := trackMouseEventData{CbSize: uint32(unsafe.Sizeof(trackMouseEventData{})), DwFlags: 0x00000002, HwndTrack: hwnd} // TME_LEAVE
	popupTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
}

// applyPopupRegion 把弹窗裁成圆角矩形，避免圆角外的透明像素被 BitBlt 成黑边。
func applyPopupRegion(hwnd uintptr, w, h, radius int32) {
	if hwnd == 0 || w <= 0 || h <= 0 {
		return
	}
	rgn, _, _ := popupCreateRoundRgn.Call(0, 0, uintptr(w+1), uintptr(h+1),
		uintptr(radius*2), uintptr(radius*2))
	if rgn == 0 {
		return
	}
	popupSetWindowRgn.Call(hwnd, rgn, 1)
}
