package main

import (
	"runtime"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
)

type confirmNotice struct {
	lines  []string
	scroll SlimScrollBarCore
}

// showConfirmNotice uses the standard confirmation card before a workbench
// window exists. Only the card starts its own message loop.
func showConfirmNotice(title, message string, dpi int32, theme themeState) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance := wapi.GetModuleHandleW("")
	if !ensureConfirmClass(instance) {
		return false
	}
	d := &nativeWindow{instance: instance, dpi: dpi, app: &appState{theme: theme}, painter: newNativePainter(dpi, theme)}
	defer d.painter.release()
	area := monitorInfo(wapi.GetForegroundWindow()).RcWork
	dc := acquireDC(0)
	if dc == 0 {
		return false
	}
	d.confirm = d.layoutConfirmNotice(dc, title, message, area)
	freeDC(0, dc)
	cp := &d.confirm
	x, y := (area.Left+area.Right-cp.w)/2, (area.Top+area.Bottom-cp.h)/2
	hwnd := wapi.CreateWindowEx(xcc.WS_EX_APPWINDOW, confirmClass, title, xcc.WS_POPUP,
		x, y, cp.w, cp.h, 0, 0, instance, 0)
	if hwnd == 0 {
		return false
	}
	defer func() {
		if d.confirm.hwnd != 0 {
			wapi.DestroyWindow(hwnd)
		}
	}()
	cp.hwnd = hwnd
	confirmOwners.Store(hwnd, d)
	disableWindowTransitions(hwnd)
	applyPopupRegion(hwnd, cp.w, cp.h, d.px(10))
	preRendered := popupRenderOffscreen(hwnd, cp.w, cp.h, d.paintConfirm)
	popupShowFirstFrame(hwnd, x, y, cp.w, cp.h, preRendered, true)
	wapi.SetForegroundWindow(hwnd)
	wapi.SetFocus(hwnd)
	var packet struct {
		msg     wapi.MSG
		padding uint32
	}
	for {
		switch wapi.GetMessage(&packet.msg, 0, 0, 0) {
		case -1:
			return false
		case 0:
			return true
		default:
			wapi.TranslateMessage(&packet.msg)
			wapi.DispatchMessage(&packet.msg)
		}
	}
}

func (d *nativeWindow) layoutConfirmNotice(dc uintptr, title, message string, area wapi.RECT) confirmPopup {
	px := d.px
	width := min(px(460), area.Right-area.Left-px(24))
	lineHeight := px(confirmLineHeight)
	usableHeight := area.Bottom - area.Top - px(24) - px(confirmBodyTop) - px(confirmFooterHeight)
	maxLines := max(1, int(usableHeight/lineHeight))
	bodyWidth := width - px(42)
	lines := d.wrapConfirmText(dc, message, bodyWidth)
	if len(lines) > maxLines {
		lines = d.wrapConfirmText(dc, message, bodyWidth-px(12))
	}
	rows := min(maxLines, len(lines))
	scroll := SlimScrollBarCore{Vertical: true, DPI: d.dpi}
	scroll.SetTrack(box(width-px(22), px(confirmBodyTop), px(10), int32(rows)*lineHeight))
	scroll.SetMetrics(int64(rows), int64(len(lines)), 0)
	height := px(confirmBodyTop) + int32(rows)*lineHeight + px(confirmFooterHeight)
	return confirmPopup{
		open: true, title: title, okLabel: "确定", hover: -1, w: width, h: height,
		notice: &confirmNotice{lines: lines, scroll: scroll},
	}
}

func (d *nativeWindow) confirmNoticeInput(hwnd uintptr, msg uint32, wParam, lParam uintptr) bool {
	cp := &d.confirm
	scroll := &cp.notice.scroll
	x, y := msgX(lParam), msgY(lParam)
	switch msg {
	case wapi.WM_KEYDOWN:
		switch wParam {
		case vkEscape, vkReturn, 0x20: // Esc, Enter, Space
			wapi.DestroyWindow(hwnd)
		case 0x21: // Page Up
			scroll.SetMetrics(scroll.Viewport, scroll.Content, scroll.Pos-scroll.Viewport)
		case 0x22: // Page Down
			scroll.SetMetrics(scroll.Viewport, scroll.Content, scroll.Pos+scroll.Viewport)
		case vkUp:
			scroll.SetMetrics(scroll.Viewport, scroll.Content, scroll.Pos-1)
		case vkDown:
			scroll.SetMetrics(scroll.Viewport, scroll.Content, scroll.Pos+1)
		default:
			return false
		}
	case wapi.WM_MOUSEWHEEL:
		delta := int64(int16(wParam >> 16))
		scroll.SetMetrics(scroll.Viewport, scroll.Content, scroll.Pos-delta/40)
	case wapi.WM_LBUTTONDOWN:
		if !scroll.OnMouseDown(int(x), int(y)) {
			return false
		}
		if scroll.Dragging {
			procSetCapture.Call(hwnd)
			if capture, _, _ := getCapture.Call(); capture != hwnd {
				scroll.OnMouseUp()
			}
		}
	case wapi.WM_MOUSEMOVE:
		changed, _ := scroll.OnMouseMove(int(x), int(y))
		if changed {
			invalidatePopup(hwnd, nil)
		}
		if !scroll.Dragging {
			trackPopupLeave(hwnd)
		}
		return scroll.Dragging
	case wapi.WM_LBUTTONUP:
		if scroll.Dragging {
			scroll.OnMouseUp()
			procReleaseCapture.Call()
		} else if inside(cp.okRect, x, y) || inside(cp.closeRect, x, y) {
			wapi.DestroyWindow(hwnd)
			return true
		}
	case 0x0215: // WM_CAPTURECHANGED
		scroll.OnMouseUp()
	case 0x02A3: // WM_MOUSELEAVE
		scroll.OnMouseLeave()
		cp.hover = -1
	default:
		return false
	}
	invalidatePopup(hwnd, nil)
	return true
}
