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
	mem        uintptr
	bmp        uintptr
	bits       unsafe.Pointer
	old        uintptr
	w, h       int32
	cornerCard wapi.RECT // original client coordinates of a packed corner bitmap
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
	popupSetWindowPos    = user32.NewProc("SetWindowPos")
	popupRedrawWindow    = user32.NewProc("RedrawWindow")
)

const (
	// 弹窗首帧在同一个消息切片内完成提交：先显示但不重绘，再同步 WM_PAINT。
	popupSwinNoActivate = 0x0010
	popupSwinShowWindow = 0x0040
	popupSwinNoRedraw   = 0x0008
	popupRdwInvalidate  = 0x0001
	popupRdwNoErase     = 0x0020
	popupRdwUpdateNow   = 0x0100

	// 首帧一次性提交的合成 Alpha 必须为 255，不做渐显。
	popupOpaqueSourceAlpha = 255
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
	buf := allocatePopupBuffer(w, h)
	if buf != nil {
		popupBuffers.Store(hwnd, buf)
	}
	return buf
}

func allocatePopupBuffer(w, h int32) *popupBuffer {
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
	var data unsafe.Pointer
	// CreateDIBSection 需要 6 个参数：hdc, pbmi, usage, ppvBits, hSection, offset。
	bmp, _, _ := popupCreateDIB.Call(screen, uintptr(unsafe.Pointer(&bi)), 0,
		uintptr(unsafe.Pointer(&data)), 0, 0)
	if bmp == 0 {
		popupDeleteDC.Call(mem)
		return nil
	}
	old, _, _ := popupSelectObj.Call(mem, bmp)
	buf := &popupBuffer{mem: mem, bmp: bmp, bits: data, old: old, w: w, h: h}
	// 32bpp Top-Down PARGB：先清为全透明，再由调用方铺满 Alpha=255 的卡片底色。
	pixels := unsafe.Slice((*uint32)(data), int(w)*int(h))
	for i := range pixels {
		pixels[i] = 0
	}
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
	buf.release()
}

func (buf *popupBuffer) release() {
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

// The layered window owns the submitted image. Only four alpha tiles are
// needed for later form repaints. Keep the full image on allocation failure.
func retainFormCorners(hwnd uintptr, src *popupBuffer, card wapi.RECT, r int32) {
	if r <= 0 || card.Left < 0 || card.Top < 0 || card.Right > src.w || card.Bottom > src.h ||
		card.Right-card.Left < 2*r || card.Bottom-card.Top < 2*r {
		return
	}
	dst := allocatePopupBuffer(2*r, 2*r)
	if dst == nil {
		return
	}
	dst.cornerCard = card
	flushIconGDI.Call()
	from, to := popupPixels(src), popupPixels(dst)
	for y := int32(0); y < 2*r; y++ {
		sy := card.Top + y
		if y >= r {
			sy = card.Bottom - 2*r + y
		}
		row := from[sy*src.w : (sy+1)*src.w]
		copy(to[y*dst.w:], row[card.Left:card.Left+r])
		copy(to[y*dst.w+r:], row[card.Right-r:card.Right])
	}
	popupBuffers.Store(hwnd, dst)
	src.release()
}

// popupPaintBuffered 在内存 DC 绘制后一次性 BitBlt 到窗口 DC。
func popupPaintBuffered(hwnd, hdc uintptr, w, h int32, draw func(memDC uintptr)) {
	buf := popupBackBuffer(hwnd, w, h)
	if buf == nil {
		draw(hdc)
		return
	}
	draw(buf.mem)
	popupMarkOpaque(buf)
	popupBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), buf.mem, 0, 0, 0x00CC0020) // SRCCOPY
}

// popupPixels 返回 32bpp Top-Down DIB 的可写像素。
func popupPixels(buf *popupBuffer) []uint32 {
	if buf == nil || buf.bits == nil || buf.w <= 0 || buf.h <= 0 {
		return nil
	}
	return unsafe.Slice((*uint32)(buf.bits), int(buf.w)*int(buf.h))
}

// popupMarkOpaque 把已绘卡片像素的 Alpha 置为 255，避免透明 DIB 上文字
// 被后续合成当作半透明处理；外部圆角由窗口 region 裁掉。
func popupMarkOpaque(buf *popupBuffer) {
	pixels := popupPixels(buf)
	for i, px := range pixels {
		pixels[i] = px | uint32(popupOpaqueSourceAlpha)<<24
	}
}

// modalBackdropProbe is an optional test-only observer invoked with the
// pixels just before they are submitted to the layered backdrop window.
var modalBackdropProbe func(hwnd uintptr, pixels []uint32, w, h int32, card wapi.RECT)

// submitModalBackdrop 绘制半透明遮罩与卡片外围软阴影，并通过
// UpdateLayeredWindow 一次性提交给分层遮罩窗。cardLocal 内部刻意保持透明：
// 卡片窗会在同一帧自行绘制不透明表面；若这里预填 pal.Surface，一旦两层显隐
// 相差一帧，屏幕中央就会闪出纯白空卡片或留下白板残影。
func (d *nativeWindow) submitModalBackdrop(backdrop uintptr, cardLocal wapi.RECT, cw, ch, dstX, dstY int32, keepCorners bool) {
	if backdrop == 0 || d == nil {
		return
	}
	buf := popupBackBuffer(backdrop, cw, ch)
	if buf == nil {
		return
	}
	pixels := popupPixels(buf)
	DrawSoftShadow(pixels, cw, ch, cardLocal, d.px(RadiusModal), d.dpi, d.app.theme.dark)
	if modalBackdropProbe != nil {
		snapshot := make([]uint32, int(cw)*int(ch))
		copy(snapshot, pixels)
		modalBackdropProbe(backdrop, snapshot, cw, ch, cardLocal)
	}
	dst := wapi.POINT{X: dstX, Y: dstY}
	size := settingsSize{CX: cw, CY: ch}
	src := wapi.POINT{}
	blend := settingsBlend{SourceConstantAlpha: 255, AlphaFormat: 1}
	settingsUpdateULW.Call(backdrop, 0, uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&size)),
		buf.mem, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 0x00000002)
	if keepCorners {
		retainFormCorners(backdrop, buf, cardLocal, d.px(RadiusModal))
	} else {
		releasePopupBuffer(backdrop)
	}
}

// popupRenderOffscreen 在窗口显示前把完整首帧画进持久 DIB。
func popupRenderOffscreen(hwnd uintptr, w, h int32, draw func(memDC uintptr)) bool {
	buf := popupBackBuffer(hwnd, w, h)
	if buf == nil {
		return false
	}
	draw(buf.mem)
	popupMarkOpaque(buf)
	return true
}

// popupShowFirstFrame 一次性显示已预绘窗口；preRendered=true 时用
// SWP_NOREDRAW 亮出并同步 RedrawWindow，避免异步 WM_PAINT 产生空白首帧。
// 需要键盘焦点的菜单/下拉使用 activate=true；Completion/Confirm 等 HUD 使用 false。
func popupShowFirstFrame(hwnd uintptr, x, y, w, h int32, preRendered, activate bool) {
	if hwnd == 0 {
		return
	}
	flags := uintptr(popupSwinShowWindow)
	if !activate {
		flags |= popupSwinNoActivate
	}
	if preRendered {
		flags |= popupSwinNoRedraw
	}
	// HWND_TOP：所有浮层都是 mainHWND 的 owned popup，不再越权 TOPMOST。
	popupSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), flags)
	if preRendered {
		popupRedrawWindow.Call(hwnd, 0, 0, popupRdwInvalidate|popupRdwUpdateNow|popupRdwNoErase)
	} else {
		invalidatePopup(hwnd, nil)
	}
}

// releaseAllPopupBuffers 在主题切换后丢弃所有旧主题离屏位图，下一次打开
// 任意浮层时按新主题重新生成。
func releaseAllPopupBuffers() {
	popupBuffers.Range(func(key, _ any) bool {
		if hwnd, ok := key.(uintptr); ok {
			releasePopupBuffer(hwnd)
		}
		return true
	})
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
