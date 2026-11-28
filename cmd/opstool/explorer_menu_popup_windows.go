package main

// explorer_menu_popup_windows.go · 真正的 WS_POPUP 右键菜单窗口。
//
// 独立无边框置顶窗口 + CS_DROPSHADOW，位置按鼠标所在显示器工作区自动翻转；
// 绘制复用 paintExplorerMenu 的局部版本（原点 0,0）。

import (
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

var (
	menuClassOnce sync.Once
	menuClassName = "OpsToolExplorerMenuV5"
	menuClassOK   bool
	menuOwners    sync.Map

	registerMenuClass = user32.NewProc("RegisterClassExW")
	getClientRectW    = user32.NewProc("GetClientRect")
	monitorFromPoint  = user32.NewProc("MonitorFromPoint")
	getMonitorInfo    = user32.NewProc("GetMonitorInfoW")
	showWindowNative  = user32.NewProc("ShowWindow")
	destroyWindowW    = user32.NewProc("DestroyWindow")
	setWindowLongPtrW = user32.NewProc("SetWindowLongPtrW")
	getWindowLongPtrW = user32.NewProc("GetWindowLongPtrW")
	beginPaintW       = user32.NewProc("BeginPaint")
	endPaintW         = user32.NewProc("EndPaint")
	getDCW            = user32.NewProc("GetDC")
	releaseDCW        = user32.NewProc("ReleaseDC")
)

type monitorInfoW struct {
	CbSize    uint32
	RcMonitor wapi.RECT
	RcWork    wapi.RECT
	DwFlags   uint32
}

func ensureMenuClass(instance uintptr) bool {
	menuClassOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(menuClassName)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{
			CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
			Style:         0x00020000 | 0x0008, // CS_DROPSHADOW | CS_DBLCLKS
			LpfnWndProc:   syscall.NewCallback(menuWndProc),
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := registerMenuClass.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			menuClassOK = true
		}
	})
	return menuClassOK
}

// menuScreenRect 计算屏幕坐标下不越出工作区的菜单矩形。
func (d *nativeWindow) menuScreenRect(x, y, w, h int32) wapi.RECT {
	pt := wapi.POINT{X: x, Y: y}
	mon, _, _ := monitorFromPoint.Call(uintptr(unsafe.Pointer(&pt)), 2 /*MONITOR_DEFAULTTONEAREST*/)
	work := wapi.RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1080}
	if mon != 0 {
		mi := monitorInfoW{CbSize: uint32(unsafe.Sizeof(monitorInfoW{}))}
		if ok, _, _ := getMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
			work = mi.RcWork
		}
	}
	left, top := x, y
	if left+w > work.Right-d.px(4) {
		left = x - w
	}
	if left < work.Left+d.px(4) {
		left = work.Left + d.px(4)
	}
	if top+h > work.Bottom-d.px(4) {
		top = y - h
	}
	if top < work.Top+d.px(4) {
		top = work.Top + d.px(4)
	}
	return box(left, top, w, h)
}

// openExplorerMenuPopup 在屏幕坐标 (x,y) 打开独立菜单窗口。
func (d *nativeWindow) openExplorerMenuPopup(s *session, n *explorerNode, screenX, screenY int32) {
	if d == nil || d.hwnd == 0 || s == nil || n == nil {
		return
	}
	if !ensureMenuClass(d.instance) {
		return
	}
	items := d.explorerMenuItems(s, n)
	if len(items) == 0 {
		return
	}
	// 测量：用主窗口 DC 计算文字宽度。
	mainDC, _, _ := getDCW.Call(d.hwnd)
	w := d.px(184)
	h := d.px(8)
	for _, it := range items {
		if it.sep {
			h += d.px(9)
			continue
		}
		lw := textWidth(mainDC, d.painter.body, it.label) + d.px(13) + d.px(8) + d.px(20) + d.px(56)
		if it.shortcut != "" {
			lw += textWidth(mainDC, d.painter.table, it.shortcut) + d.px(18)
		}
		w = max(w, min(d.px(260), lw))
		h += d.px(30)
	}
	releaseDCW.Call(d.hwnd, mainDC)
	rect := d.menuScreenRect(screenX, screenY, w, h)

	hwnd := wapi.CreateWindowEx(0x00000008|0x00000080, menuClassName, "",
		0x80000000|0x04000000, rect.Left, rect.Top, rect.Right-rect.Left, rect.Bottom-rect.Top,
		d.hwnd, 0, d.instance, 0)
	if hwnd == 0 {
		return
	}
	d.explorerMenu = explorerMenuState{
		open: true, x: rect.Left, y: rect.Top, items: items, hover: -1, focus: -1,
		nodeID: n.id, assetID: n.asset, session: s.id,
		rect: box(0, 0, rect.Right-rect.Left, rect.Bottom-rect.Top),
	}
	d.explorerMenuHwnd = hwnd
	menuOwners.Store(hwnd, d)
	showWindowNative.Call(hwnd, 5 /*SW_SHOW*/)
	wapi.SetFocus(hwnd)
	invalidate(hwnd)
}

// closeMenuPopup 销毁菜单窗口。
func (d *nativeWindow) closeMenuPopup() {
	if d.explorerMenuHwnd != 0 {
		hwnd := d.explorerMenuHwnd
		d.explorerMenuHwnd = 0
		menuOwners.Delete(hwnd)
		destroyWindowW.Call(hwnd)
	}
	d.explorerMenu = explorerMenuState{}
	d.invalidate()
}

func (d *nativeWindow) menuPopupInvalidate() {
	if d.explorerMenuHwnd != 0 {
		invalidatePopup(d.explorerMenuHwnd, nil)
	}
}

// menuWndProc 是菜单窗口过程。
func menuWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := menuOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x000F: // WM_PAINT
		var ps struct {
			Hdc       uintptr
			Erase     int32
			RcPaint   wapi.RECT
			Restore   int32
			IncUpdate int32
			Reserved  [32]byte
		}
		dc, _, _ := beginPaintW.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 && d != nil {
			w, h := int32(d.explorerMenu.rect.Right), int32(d.explorerMenu.rect.Bottom)
			popupPaintBuffered(hwnd, dc, w, h, func(mem uintptr) { d.paintMenuPopup(mem) })
		}
		endPaintW.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0200: // WM_MOUSEMOVE
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			d.explorerMenuMouseMove(x, y)
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			d.explorerMenuClick(x, y)
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		if d != nil {
			d.explorerMenuKey(wParam)
			d.menuPopupInvalidate()
		}
		return 0
	case 0x0008: // WM_KILLFOCUS
		if d != nil {
			d.closeMenuPopup()
		}
		return 0
	case 0x02A3: // WM_MOUSELEAVE
		if d != nil {
			if d.explorerMenu.hover != -1 {
				d.explorerMenu.hover = -1
				invalidatePopup(hwnd, nil)
			}
		}
		return 0
	case 0x0010: // WM_CLOSE
		destroyWindowW.Call(hwnd)
		return 0
	case 0x0002: // WM_DESTROY
		releasePopupBuffer(hwnd)
		return 0
	case 0x020A: // WM_MOUSEWHEEL
		if d != nil {
			d.closeMenuPopup()
		}
		return 0
	case 0x0014: // WM_ERASEBKGND
		return 1
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

var defWindowProc = user32.NewProc("DefWindowProcW")
