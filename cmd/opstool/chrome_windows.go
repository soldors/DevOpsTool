package main

import (
	"runtime"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"
)

const (
	wmNCCalcSize      = 0x0083
	wmNCHitTest       = 0x0084
	wmNCPaint         = 0x0085
	wmNCActivate      = 0x0086
	wmGetMinMaxInfo   = 0x0024
	wmEraseBackground = 0x0014
	wmDrawItem        = 0x002b
	odsSelected       = 0x0001
	odsFocus          = 0x0010
	odsHotLight       = 0x0040
	dtCenter          = 0x0001
	dtVCenter         = 0x0004
	dtSingleLine      = 0x0020
	dtNoPrefix        = 0x0800
	dtEndEllipsis     = 0x8000

	chromeBase    = 0x121b28
	chromeTitle   = 0x0e1622
	chromeLine    = 0x2a394d
	chromeText    = 0xe7effa
	chromeMuted   = 0x9bacc2
	chromeButton  = 0x202e40
	chromeHover   = 0x2a3c53
	chromePressed = 0x214d92
	chromeAccent  = 0x215fc6
	chromeLink    = 0x85b6ff
	chromeDanger  = 0x9e3547
)

var (
	beginPaint       = user32.NewProc("BeginPaint")
	endPaint         = user32.NewProc("EndPaint")
	fillClientRect   = user32.NewProc("FillRect")
	frameClientRect  = user32.NewProc("FrameRect")
	drawClientText   = user32.NewProc("DrawTextW")
	invalidateRect   = user32.NewProc("InvalidateRect")
	enableWindow     = user32.NewProc("EnableWindow")
	gdi32            = windows.NewLazySystemDLL("gdi32.dll")
	getStockObject   = gdi32.NewProc("GetStockObject")
	createFont       = gdi32.NewProc("CreateFontW")
	deleteObject     = gdi32.NewProc("DeleteObject")
	selectObject     = gdi32.NewProc("SelectObject")
	setBrushColor    = gdi32.NewProc("SetDCBrushColor")
	setPenColor      = gdi32.NewProc("SetDCPenColor")
	setBkMode        = gdi32.NewProc("SetBkMode")
	setTextColor     = gdi32.NewProc("SetTextColor")
	moveTo           = gdi32.NewProc("MoveToEx")
	lineTo           = gdi32.NewProc("LineTo")
	dwmSetWindowAttr = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
)

type paintStruct struct {
	dc      uintptr
	erase   int32
	paint   wapi.RECT
	restore int32
	update  int32
	reserve [32]byte
}

type drawItem struct {
	controlType, id, itemID, action, state uint32
	hwnd, dc                               uintptr
	rect                                   wapi.RECT
	data                                   uintptr
}

type minMaxInfo struct {
	reserved, maxSize, maxPosition, minTrackSize, maxTrackSize wapi.POINT
}

type nativePainter struct {
	text, title, small, strong uintptr
	brush, pen                 uintptr
}

func newNativePainter(dpi int32) nativePainter {
	brush, _, _ := getStockObject.Call(18) // DC_BRUSH
	pen, _, _ := getStockObject.Call(19)   // DC_PEN
	return nativePainter{
		brush: brush, pen: pen,
		text:   makeNativeFont(14, 400, dpi),
		title:  makeNativeFont(17, 600, dpi),
		small:  makeNativeFont(13, 400, dpi),
		strong: makeNativeFont(14, 600, dpi),
	}
}

func makeNativeFont(size, weight, dpi int32) uintptr {
	face, _ := windows.UTF16PtrFromString("Segoe UI")
	height := -(size*dpi + 48) / 96
	font, _, _ := createFont.Call(uintptr(height), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 4, 0,
		uintptr(unsafe.Pointer(face)))
	runtime.KeepAlive(face)
	return font
}

func (p nativePainter) release() {
	for _, font := range [...]uintptr{p.text, p.title, p.small, p.strong} {
		if font != 0 {
			deleteObject.Call(font)
		}
	}
}

func colorRef(rgb uint32) uintptr {
	return uintptr((rgb&0xff)<<16 | rgb&0xff00 | rgb>>16)
}

func (p nativePainter) fill(dc uintptr, rect wapi.RECT, color uint32) {
	setBrushColor.Call(dc, colorRef(color))
	fillClientRect.Call(dc, uintptr(unsafe.Pointer(&rect)), p.brush)
}

func (p nativePainter) frame(dc uintptr, rect wapi.RECT, color uint32) {
	setBrushColor.Call(dc, colorRef(color))
	frameClientRect.Call(dc, uintptr(unsafe.Pointer(&rect)), p.brush)
}

func drawNativeText(dc uintptr, rect wapi.RECT, font uintptr, color uint32, text string, flags uintptr) {
	chars, err := windows.UTF16FromString(text)
	if err != nil || len(chars) <= 1 {
		return
	}
	previous, _, _ := selectObject.Call(dc, font)
	setBkMode.Call(dc, 1) // TRANSPARENT
	setTextColor.Call(dc, colorRef(color))
	drawClientText.Call(dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1), uintptr(unsafe.Pointer(&rect)),
		dtSingleLine|dtVCenter|dtNoPrefix|dtEndEllipsis|flags)
	if previous != 0 {
		selectObject.Call(dc, previous)
	}
}

func (p nativePainter) stroke(dc uintptr, fromX, fromY, toX, toY int32, color uint32) {
	previous, _, _ := selectObject.Call(dc, p.pen)
	setPenColor.Call(dc, colorRef(color))
	moveTo.Call(dc, uintptr(fromX), uintptr(fromY), 0)
	lineTo.Call(dc, uintptr(toX), uintptr(toY))
	if previous != 0 {
		selectObject.Call(dc, previous)
	}
}

func (d *nativeWindow) paintWindow(hwnd uintptr, popup bool) {
	var paint paintStruct
	dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
	if dc == 0 {
		return
	}
	defer func() { endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint))) }()
	var rect wapi.RECT
	wapi.GetClientRect(hwnd, &rect)
	p, px := d.painter, d.px
	p.fill(dc, rect, chromeBase)
	p.frame(dc, rect, chromeLine)
	p.fill(dc, wapi.RECT{Left: 1, Top: 1, Right: rect.Right - 1, Bottom: px(titleHeight)}, chromeTitle)
	p.fill(dc, wapi.RECT{Left: 1, Top: px(titleHeight) - 1, Right: rect.Right - 1, Bottom: px(titleHeight)}, chromeLine)
	if popup {
		drawNativeText(dc, box(px(20), 0, rect.Right-px(40), px(titleHeight)), p.title, chromeText, "工作台说明", 0)
		drawNativeText(dc, box(px(20), px(62), rect.Right-px(40), px(26)), p.text, chromeText, "当前工作区包含两份可编辑的本地 SQL 示例。", 0)
		drawNativeText(dc, box(px(20), px(94), rect.Right-px(40), px(26)), p.text, chromeMuted, "F5 检查界面响应，Ctrl+Tab 切换脚本。", 0)
		return
	}
	p.fill(dc, box(px(16), px(12), px(24), px(24)), chromeAccent)
	p.stroke(dc, px(22), px(19), px(27), px(24), chromeText)
	p.stroke(dc, px(27), px(24), px(22), px(29), chromeText)
	p.stroke(dc, px(29), px(28), px(35), px(28), chromeText)
	drawNativeText(dc, box(px(50), 1, px(74), px(titleHeight-1)), p.title, chromeText, "OpsTool", 0)
	p.fill(dc, box(px(126), px(17), 1, px(14)), chromeLine)
	drawNativeText(dc, box(px(140), 1, px(110), px(titleHeight-1)), p.text, chromeMuted, "SQL 工作台", 0)
	d.paintWorkbench(dc)
}

func (d *nativeWindow) drawControl(item *drawItem) {
	if item == nil || item.dc == 0 {
		return
	}
	id, p := int(item.id), d.painter
	if d.drawWorkbenchControl(item, id) {
		return
	}
	if id < nativeTabFirst || id > nativeDialogOK {
		return
	}
	caption := id >= nativeMinimize && id <= nativeClose
	background := uint32(chromeButton)
	switch {
	case caption:
		background = chromeTitle
	case id == nativeDialogOK:
		background = chromeAccent
	}
	if item.state&odsSelected != 0 {
		background = chromePressed
	} else if item.state&odsHotLight != 0 {
		background = chromeHover
	}
	if id == nativeClose && item.state&(odsSelected|odsHotLight) != 0 {
		background = chromeDanger
	}
	p.fill(item.dc, item.rect, background)
	if caption {
		d.drawCaptionGlyph(item, id)
	} else {
		border := uint32(chromeLine)
		if item.state&odsFocus != 0 {
			border = chromeLink
		}
		p.frame(item.dc, item.rect, border)
		label := "确定"
		if id != nativeDialogOK {
			label = nativeButtonLabels[id-nativeTabFirst]
		}
		drawNativeText(item.dc, item.rect, p.text, chromeText, label, dtCenter)
	}
}

func (d *nativeWindow) drawCaptionGlyph(item *drawItem, id int) {
	p, dc := d.painter, item.dc
	x, y, r := (item.rect.Left+item.rect.Right)/2, (item.rect.Top+item.rect.Bottom)/2, d.px(5)
	switch id {
	case nativeMinimize:
		p.stroke(dc, x-r, y+1, x+r+1, y+1, chromeText)
	case nativeMaximize:
		if d.maximized {
			p.frame(dc, wapi.RECT{Left: x - r + 2, Top: y - r - 1, Right: x + r + 2, Bottom: y + r - 1}, chromeText)
		}
		square := wapi.RECT{Left: x - r, Top: y - r, Right: x + r, Bottom: y + r}
		p.frame(dc, square, chromeText)
	case nativeClose:
		p.stroke(dc, x-r, y-r, x+r+1, y+r+1, chromeText)
		p.stroke(dc, x-r, y+r, x+r+1, y-r-1, chromeText)
	}
}

func invalidate(hwnd uintptr) {
	invalidateRect.Call(hwnd, 0, 0)
}

func monitorInfo(hwnd uintptr) wapi.MONITORINFO {
	var info wapi.MONITORINFO
	monitor := wapi.MonitorFromWindow(hwnd, wapi.MONITOR_DEFAULTTONEAREST)
	if !wapi.GetMonitorInfo(monitor, &info) {
		info.RcMonitor = wapi.RECT{Right: wapi.GetSystemMetrics(wapi.SM_CXSCREEN), Bottom: wapi.GetSystemMetrics(wapi.SM_CYSCREEN)}
		info.RcWork = info.RcMonitor
	}
	return info
}

func (d *nativeWindow) setWindowLimits(hwnd, lParam uintptr) {
	limits := messagePointer[minMaxInfo](lParam)
	if limits == nil {
		return
	}
	info := monitorInfo(hwnd)
	work := info.RcWork
	limits.maxPosition = wapi.POINT{X: work.Left - info.RcMonitor.Left, Y: work.Top - info.RcMonitor.Top}
	limits.maxSize = wapi.POINT{X: work.Right - work.Left, Y: work.Bottom - work.Top}
	limits.minTrackSize = wapi.POINT{X: min(d.px(490), limits.maxSize.X), Y: min(d.px(280), limits.maxSize.Y)}
}

func (d *nativeWindow) hitTest(hwnd, lParam uintptr) uintptr {
	const (
		client      = 1
		caption     = 2
		left        = 10
		right       = 11
		top         = 12
		topLeft     = 13
		topRight    = 14
		bottom      = 15
		bottomLeft  = 16
		bottomRight = 17
	)
	var rect wapi.RECT
	wapi.GetWindowRect(hwnd, &rect)
	x, y := int32(int16(lParam)), int32(int16(lParam>>16))
	if !d.maximized {
		border := d.px(6)
		l, r, t, b := x < rect.Left+border, x >= rect.Right-border, y < rect.Top+border, y >= rect.Bottom-border
		switch {
		case t && l:
			return topLeft
		case t && r:
			return topRight
		case b && l:
			return bottomLeft
		case b && r:
			return bottomRight
		case t:
			return top
		case b:
			return bottom
		case l:
			return left
		case r:
			return right
		}
	}
	if y < rect.Top+d.px(titleHeight) {
		return caption
	}
	return client
}

// Win32 owns these message payloads until the callback returns.
func messagePointer[T any](value uintptr) *T {
	return *(**T)(unsafe.Pointer(&value))
}

func applyDWMDecoration(hwnd uintptr) {
	if dwmSetWindowAttr.Find() != nil {
		return
	}
	nonClientPolicy := uint32(1) // DWMNCRP_DISABLED
	dwmSetWindowAttr.Call(hwnd, 2, uintptr(unsafe.Pointer(&nonClientPolicy)), 4)
	corner, border := uint32(1), uint32(0xfffffffe) // DWMWCP_DONOTROUND, DWMWA_COLOR_NONE
	dwmSetWindowAttr.Call(hwnd, 33, uintptr(unsafe.Pointer(&corner)), 4)
	dwmSetWindowAttr.Call(hwnd, 34, uintptr(unsafe.Pointer(&border)), 4)
}

func (d *nativeWindow) showPopup() {
	if d.popup != 0 {
		return
	}
	var owner wapi.RECT
	wapi.GetWindowRect(d.hwnd, &owner)
	width, height := d.px(432), d.px(185)
	popup := wapi.CreateWindowEx(0, nativeClass, "工作台说明", xcc.WS_POPUP|xcc.WS_CLIPCHILDREN,
		(owner.Left+owner.Right-width)/2, (owner.Top+owner.Bottom-height)/2, width, height, d.hwnd, 0, d.instance, 0)
	if popup == 0 {
		return
	}
	d.popup = popup
	applyDWMDecoration(popup)
	ok := d.button(popup, nativeDialogOK, "确定")
	if ok == 0 {
		wapi.DestroyWindow(popup)
		d.popup = 0
		return
	}
	wapi.MoveWindow(ok, width-d.px(96), height-d.px(45), d.px(80), d.px(30), true)
	enableWindow.Call(d.hwnd, 0)
	wapi.ShowWindow(popup, xcc.SW_SHOW)
	wapi.SetFocus(ok)
}

func (d *nativeWindow) closePopup() {
	popup := d.popup
	if popup == 0 {
		return
	}
	enableWindow.Call(d.hwnd, 1)
	wapi.DestroyWindow(popup)
	d.popup = 0
	wapi.SetForegroundWindow(d.hwnd)
	d.panes[d.active].Focus()
}

func (d *nativeWindow) popupProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case wapi.WM_PAINT:
		d.paintWindow(hwnd, true)
		return 0
	case wmEraseBackground:
		return 1
	case wmDrawItem:
		d.drawControl(messagePointer[drawItem](lParam))
		return 1
	case wmClose:
		d.closePopup()
		return 0
	case wmCommand:
		if wParam == uintptr(nativeDialogOK) {
			d.closePopup()
			return 0
		}
	}
	return wapi.DefWindowProc(hwnd, message, wParam, lParam)
}
