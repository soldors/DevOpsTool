package main

// explorer_menu_popup_windows.go · 真正的 WS_POPUP 右键菜单窗口。
//
// 独立无边框置顶窗口 + CS_DROPSHADOW，位置按鼠标所在显示器工作区自动翻转；
// 绘制复用 paintExplorerMenu 的局部版本（原点 0,0）。

import (
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"

	"opstool/internal/core/browse"
)

var (
	menuClassOnce sync.Once
	menuClassName = "OpsToolExplorerMenuV5"
	menuClassOK   bool
	menuOwners    sync.Map

	monitorFromRect   = user32.NewProc("MonitorFromRect")
	monitorFromWindow = user32.NewProc("MonitorFromWindow")
	getMonitorInfo    = user32.NewProc("GetMonitorInfoW")
	showWindowNative  = user32.NewProc("ShowWindow")
	setWindowLongPtrW = user32.NewProc("SetWindowLongPtrW")
	getWindowLongPtrW = user32.NewProc("GetWindowLongPtrW")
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
			Style:         0x0008, // CS_DBLCLKS（不使用 CS_DROPSHADOW，去掉系统投影）
			HbrBackground: 0,      // 禁止系统背景刷在首帧预涂
			LpfnWndProc:   syscall.NewCallback(menuWndProc),
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			menuClassOK = true
		}
	})
	return menuClassOK
}

// fitMenuRect 在屏幕工作区内放置菜单：水平放不下时翻到光标左侧；垂直
// 越界时优先贴工作区底边整体上移，而不是无脑翻到光标上方冲顶。
func fitMenuRect(mouseX, mouseY, w, h int32, work wapi.RECT, margin int32) wapi.RECT {
	if margin < 0 {
		margin = 0
	}
	workW, workH := work.Right-work.Left, work.Bottom-work.Top
	if workW <= 0 || workH <= 0 {
		return box(mouseX, mouseY, w, h)
	}
	if w > workW-2*margin {
		w = max(0, workW-2*margin)
	}
	if h > workH-2*margin {
		h = max(0, workH-2*margin)
	}
	x, y := mouseX, mouseY
	if x+w > work.Right-margin {
		// 右侧放不下：翻到锚点左侧；翻转后仍越界时贴住工作区右缘，
		// 绝不让菜单飞到相邻/不存在的显示器上。
		x = mouseX - w
		if x+w > work.Right-margin {
			x = work.Right - margin - w
		}
	}
	if x < work.Left+margin {
		x = work.Left + margin
	}
	if y+h > work.Bottom-margin {
		y = work.Bottom - h - margin
	}
	if y < work.Top+margin {
		y = work.Top + margin
	}
	return box(x, y, w, h)
}

// menuScreenRect 计算屏幕坐标下不越出工作区的菜单矩形。
func (d *nativeWindow) menuScreenRect(x, y, w, h int32) wapi.RECT {
	work := d.workAreaAtPoint(x, y)
	return fitMenuRect(x, y, w, h, work, d.px(8))
}

// openExplorerMenuPopup 在屏幕坐标 (x,y) 打开独立菜单窗口。
func (d *nativeWindow) openExplorerMenuPopup(s *session, n *explorerNode, screenX, screenY int32) {
	if d == nil || d.hwnd == 0 || s == nil || n == nil {
		return
	}
	d.showExplorerMenuPopup(s, n.id, n.asset, d.explorerMenuItems(s, n), d.explorerMenuHeader(n), screenX, screenY)
}

// openBlankExplorerMenu 空白区右键菜单。
func (d *nativeWindow) openBlankExplorerMenu(s *session, screenX, screenY int32) {
	items := []explorerMenuEntry{
		{label: "刷新连接列表", kind: "refresh-all", icon: menuIconRefresh},
		{label: "新建连接…", kind: "new-connection", icon: menuIconPlus, disabled: true},
		{sep: true},
		{label: "全部折叠", kind: "collapse-all", icon: menuIconFolder},
	}
	d.showExplorerMenuPopup(s, "", "", items, "对象浏览器", screenX, screenY)
}

func (d *nativeWindow) showExplorerMenuPopup(s *session, nodeID, assetID string, items []explorerMenuEntry, header string, screenX, screenY int32) {
	d.showExplorerMenuPopupAt(s, nodeID, assetID, items, header, screenX, screenY, nil)
}

// menuPlacement 控制锚定菜单的方向与水平对齐方式。
type menuPlacement struct {
	upward    bool
	alignLeft bool
}

func (d *nativeWindow) showExplorerMenuPopupAt(s *session, nodeID, assetID string, items []explorerMenuEntry, header string, screenX, screenY int32, anchor *wapi.RECT) {
	d.showExplorerMenuPopupAtPlaced(s, nodeID, assetID, items, header, screenX, screenY, anchor, menuPlacement{})
}

func (d *nativeWindow) showExplorerMenuPopupAtPlaced(s *session, nodeID, assetID string, items []explorerMenuEntry, header string, screenX, screenY int32, anchor *wapi.RECT, place menuPlacement) {
	if !ensureMenuClass(d.instance) || len(items) == 0 {
		return
	}
	d.closeMenuPopup()
	mainDC, _, _ := procGetDC.Call(d.hwnd)
	hasIcon, hasCheck := menuItemsFeatures(items)
	w := d.px(192)
	if !hasIcon {
		w = d.px(148)
	}
	h := d.px(2 * menuPadding)
	if header != "" {
		h += d.px(menuHeaderHeight)
		w = max(w, textWidth(mainDC, d.painter.menuHeader, header)+d.px(28))
	}
	for _, it := range items {
		if it.sep {
			h += d.px(menuSeparator)
			continue
		}
		if it.section {
			h += d.px(menuSectionHeight)
			continue
		}
		w = max(w, min(menuMaxRowWidth(d), d.menuEntryWidthFor(mainDC, it, hasIcon, hasCheck)))
		h += d.px(menuRowHeight)
	}
	procReleaseDC.Call(d.hwnd, mainDC)
	// 高 DPI 防超屏：高度钳位到工作区并启用内部滚动。
	maxScroll := 0
	if work := workAreaAt(screenX, screenY); work.Bottom-work.Top > 0 {
		maxH := work.Bottom - work.Top - d.px(16)
		if h > maxH {
			maxScroll = int(h - maxH)
			h = maxH
		}
	}
	rect := d.menuScreenRect(screenX, screenY, w, h)
	if anchor != nil {
		// 下拉菜单宽度不小于触发控件，保证与控件左/右缘对齐。
		if aw := anchor.Right - anchor.Left; aw > w {
			w = aw
		}
		work := d.workAreaAtPoint(anchor.Right-1, anchor.Bottom-1)
		if body, ok := d.modalFitWorkRect(); ok && rectIntersectionArea(*anchor, body) > 0 {
			// 模态内下拉限定在表单体内展开，空间不足时自动向上翻转，不盖 Header/Footer。
			work = body
		}
		if place.upward || place.alignLeft {
			rect = fitDropdownMenuPlaced(*anchor, w, h, work, d.px(8), d.px(2), place)
		} else {
			rect = fitDropdownMenu(*anchor, w, h, work, d.px(8), d.px(2))
		}
		maxScroll += int(h - (rect.Bottom - rect.Top))
		w, h = rect.Right-rect.Left, rect.Bottom-rect.Top
	}
	hwnd := wapi.CreateWindowEx(0x00000080, menuClassName, "",
		0x80000000|0x04000000, rect.Left, rect.Top, rect.Right-rect.Left, rect.Bottom-rect.Top,
		d.hwnd, 0, d.instance, 0)
	if hwnd == 0 {
		return
	}
	state := explorerMenuState{
		open: true, x: rect.Left, y: rect.Top, items: items, hover: -1, focus: -1,
		nodeID: nodeID, assetID: assetID, session: s.id, sessionRef: s, subParent: -1, header: header, maxScroll: maxScroll,
		rect: box(0, 0, rect.Right-rect.Left, rect.Bottom-rect.Top),
	}
	if anchor != nil {
		state.anchor, state.anchorSet = *anchor, true
		state.anchorUp, state.anchorAlignLeft = place.upward, place.alignLeft
	}
	d.explorerMenu = state
	d.explorerMenuHwnd = hwnd
	menuOwners.Store(hwnd, d)
	disableWindowTransitions(hwnd)
	applyPopupRegion(hwnd, w, h, d.px(8))
	preRendered := popupRenderOffscreen(hwnd, w, h, func(mem uintptr) { d.paintMenuPopup(mem) })
	popupShowFirstFrame(hwnd, rect.Left, rect.Top, w, h, preRendered, true)
	d.showMenuShadow(hwnd)
	wapi.SetFocus(hwnd)
}

func (d *nativeWindow) menuApproxSize(items []explorerMenuEntry, header string) (w, h int32) {
	w, h = d.px(192), d.px(2*menuPadding)
	if header != "" {
		h += d.px(menuHeaderHeight)
	}
	for _, it := range items {
		switch {
		case it.sep:
			h += d.px(menuSeparator)
		case it.section:
			h += d.px(menuSectionHeight)
		default:
			h += d.px(menuRowHeight)
		}
	}
	return
}

// modalFitWorkRect 返回当前表单模态体在屏幕坐标中的可用区域。
func (d *nativeWindow) modalFitWorkRect() (wapi.RECT, bool) {
	if d == nil || !d.modal.open || d.modal.hwnd == 0 {
		return wapi.RECT{}, false
	}
	var local wapi.RECT
	switch d.modal.kind {
	case modalConn:
		local = d.modal.connBodyRect
	case modalSSHHost:
		if ui := d.modal.sshHostUI; ui != nil && ui.body.Right > ui.body.Left {
			h := apiNetworkOwnedHWND(d)
			if h == 0 {
				return wapi.RECT{}, false
			}
			var origin wapi.POINT
			wapi.ClientToScreen(h, &origin)
			return wapi.RECT{
				Left: origin.X + ui.body.Left, Top: origin.Y + ui.body.Top,
				Right: origin.X + ui.body.Right, Bottom: origin.Y + ui.body.Bottom,
			}, true
		}
		local = wapi.RECT{}
	default:
		return wapi.RECT{}, false
	}
	if local.Right <= local.Left || local.Bottom <= local.Top {
		return wapi.RECT{}, false
	}
	return d.modalRectToScreen(local), true
}

// closeMenuPopup 销毁菜单窗口。
func (d *nativeWindow) closeMenuPopup() {
	d.closeExplorerSubmenu()
	if d.explorerMenuHwnd != 0 {
		hwnd := d.explorerMenuHwnd
		d.explorerMenuHwnd = 0
		menuOwners.Delete(hwnd)
		procDestroyWindow.Call(hwnd)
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
		dc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 && d != nil {
			if hwnd == d.explorerMenu.subHwnd {
				w, h := int32(d.explorerMenu.subRect.Right), int32(d.explorerMenu.subRect.Bottom)
				popupPaintBuffered(hwnd, dc, w, h, func(mem uintptr) { d.paintExplorerSubmenu(mem) })
			} else {
				w, h := int32(d.explorerMenu.rect.Right), int32(d.explorerMenu.rect.Bottom)
				popupPaintBuffered(hwnd, dc, w, h, func(mem uintptr) { d.paintMenuPopup(mem) })
			}
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0200: // WM_MOUSEMOVE
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			if hwnd == d.explorerMenu.subHwnd {
				if !d.explorerMenu.subMouseTracking {
					trackPopupLeave(hwnd)
					d.explorerMenu.subMouseTracking = true
				}
				d.explorerSubMouseMove(x, y)
			} else {
				if !d.explorerMenu.mouseTracking {
					trackPopupLeave(hwnd)
					d.explorerMenu.mouseTracking = true
				}
				d.explorerMenuMouseMove(x, y)
			}
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			if hwnd == d.explorerMenu.subHwnd {
				d.explorerSubClick(x, y)
			} else {
				d.explorerMenuClick(x, y)
			}
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		if d != nil {
			d.explorerMenuKey(wParam)
			d.menuPopupInvalidate()
		}
		return 0
	case 0x0008: // WM_KILLFOCUS：不立即关闭，避免主窗/Scintilla 抢回焦点导致菜单一闪而过
		return 0
	case 0x02A3: // WM_MOUSELEAVE
		if d == nil {
			return 0
		}
		if hwnd == d.explorerMenuHwnd {
			d.explorerMenu.mouseTracking = false
			if !d.menuPointerInside(d.explorerMenu.subHwnd) {
				d.clearMenuHover()
				d.scheduleExplorerSubmenuClose()
			}
		} else if hwnd == d.explorerMenu.subHwnd {
			d.explorerMenu.subMouseTracking = false
			d.clearSubmenuHover()
			if !d.menuPointerInside(d.explorerMenuHwnd) {
				d.closeExplorerSubmenu()
				d.clearMenuHover()
			} else {
				d.scheduleExplorerSubmenuClose()
			}
		}
		return 0
	case 0x0010: // WM_CLOSE
		if hwnd == d.explorerMenu.subHwnd {
			d.closeExplorerSubmenu()
			return 0
		}
		procDestroyWindow.Call(hwnd)
		return 0
	case 0x0002: // WM_DESTROY
		releasePopupBuffer(hwnd)
		if d != nil {
			d.closeExplorerSubmenu()
		}
		return 0
	case 0x020A: // WM_MOUSEWHEEL：内容超屏时内部滚动，否则关闭
		if d != nil && hwnd == d.explorerMenuHwnd && d.explorerMenu.maxScroll > 0 {
			delta := int32(int16(uint16(wParam >> 16)))
			step := int(d.px(90))
			if delta > 0 {
				step = -step
			}
			d.explorerMenu.scroll = max(0, min(d.explorerMenu.maxScroll, d.explorerMenu.scroll+step))
			invalidatePopup(hwnd, nil)
			return 0
		}
		if d != nil && hwnd == d.explorerMenu.subHwnd && d.explorerMenu.subMaxScroll > 0 {
			delta := int32(int16(uint16(wParam >> 16)))
			step := int(d.px(90))
			if delta > 0 {
				step = -step
			}
			d.explorerMenu.subScroll = max(0, min(d.explorerMenu.subMaxScroll, d.explorerMenu.subScroll+step))
			invalidatePopup(hwnd, nil)
			return 0
		}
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

// openExplorerSubmenu 在父项右侧打开二级菜单（空间不足时向左翻转）。
func (d *nativeWindow) openExplorerSubmenu(parent int) {
	m := &d.explorerMenu
	if parent < 0 || parent >= len(m.items) || len(m.items[parent].children) == 0 {
		return
	}
	if !ensureMenuClass(d.instance) {
		return
	}
	if m.subHwnd != 0 && m.subParent == parent {
		return
	}
	d.closeExplorerSubmenu()
	items := m.items[parent].children
	mainDC, _, _ := procGetDC.Call(d.hwnd)
	hasIcon, hasCheck := menuItemsFeatures(items)
	w, h := d.px(184), d.px(2*menuPadding)
	if !hasIcon {
		w = d.px(148)
	}
	for _, it := range items {
		if it.sep {
			h += d.px(menuSeparator)
			continue
		}
		if it.section {
			h += d.px(menuSectionHeight)
			continue
		}
		w = max(w, min(menuMaxRowWidth(d), d.menuEntryWidthFor(mainDC, it, hasIcon, hasCheck)))
		h += d.px(menuRowHeight)
	}
	procReleaseDC.Call(d.hwnd, mainDC)
	// 父菜单是独立窗口：子菜单必须叠加父菜单窗口的屏幕矩形，而不是主窗口客户区。
	var menuRect wapi.RECT
	wapi.GetWindowRect(d.explorerMenuHwnd, &menuRect)
	// 父菜单窗口的屏幕矩形决定子菜单归属哪块显示器（支持负坐标副屏）。
	work := d.workAreaAtPoint(menuRect.Left, menuRect.Top)
	// 子菜单同样钳位到工作区；超出部分用滚轮/键盘滚动，避免底部项无法点击。
	subMaxScroll := 0
	if maxH := work.Bottom - work.Top - d.px(16); maxH > 0 && h > maxH {
		subMaxScroll = int(h - maxH)
		h = maxH
	}
	sub := submenuScreenRect(menuRect, d.menuItemRectAt(parent), w, h, work, d.px(2))
	x, y := sub.Left, sub.Top
	hwnd := wapi.CreateWindowEx(0x00000080, menuClassName, "",
		0x80000000|0x04000000, x, y, w, h, d.hwnd, 0, d.instance, 0)
	if hwnd == 0 {
		return
	}
	m.subHwnd = hwnd
	m.subItems = items
	m.subParent = parent
	m.subHover = -1
	m.subScroll = 0
	m.subMaxScroll = subMaxScroll
	m.subMouseTracking = false
	m.subRect = box(0, 0, w, h)
	menuOwners.Store(hwnd, d)
	disableWindowTransitions(hwnd)
	applyPopupRegion(hwnd, w, h, d.px(8))
	preRendered := popupRenderOffscreen(hwnd, w, h, func(mem uintptr) { d.paintExplorerSubmenu(mem) })
	popupShowFirstFrame(hwnd, x, y, w, h, preRendered, false)
	d.showMenuShadow(hwnd)
}

func (d *nativeWindow) closeExplorerSubmenu() {
	m := &d.explorerMenu
	if m.subHwnd != 0 {
		hwnd := m.subHwnd
		m.subHwnd = 0
		menuOwners.Delete(hwnd)
		procDestroyWindow.Call(hwnd)
	}
	m.subItems = nil
	m.subRect = wapi.RECT{}
	m.subHover = -1
	m.subScroll = 0
	m.subMaxScroll = 0
	m.subParent = -1
	m.subMouseTracking = false
}

// paintExplorerSubmenu 复用主菜单绘制器渲染二级菜单。
func (d *nativeWindow) paintExplorerSubmenu(dc uintptr) {
	m := &d.explorerMenu
	if m.subHwnd == 0 || len(m.subItems) == 0 {
		return
	}
	savedItems, savedRects, savedHover, savedFocus, savedRect := m.items, m.itemRects, m.hover, m.focus, m.rect
	savedHeader, savedScroll, savedMaxScroll := m.header, m.scroll, m.maxScroll
	m.items, m.itemRects, m.hover, m.focus, m.rect = m.subItems, nil, m.subHover, -1, m.subRect
	m.header, m.scroll, m.maxScroll = "", m.subScroll, m.subMaxScroll
	d.paintMenuAt(dc, m.subRect)
	m.items, m.itemRects, m.hover, m.focus, m.rect = savedItems, savedRects, savedHover, savedFocus, savedRect
	m.header, m.scroll, m.maxScroll = savedHeader, savedScroll, savedMaxScroll
}

func (d *nativeWindow) explorerSubMouseMove(x, y int32) {
	m := &d.explorerMenu
	if m.subHwnd == 0 {
		return
	}
	hover := -1
	for i, r := range d.subItemRects() {
		if r != (wapi.RECT{}) && inside(r, x, y) {
			hover = i
		}
	}
	if hover != m.subHover {
		m.subHover = hover
		m.subFocus = -1
		invalidatePopup(m.subHwnd, nil)
	}
}

func (d *nativeWindow) explorerSubClick(x, y int32) {
	m := &d.explorerMenu
	if m.subHwnd == 0 {
		return
	}
	for i, r := range d.subItemRects() {
		if r == (wapi.RECT{}) || !inside(r, x, y) {
			continue
		}
		if m.subItems[i].disabled || m.subItems[i].sep {
			return
		}
		d.explorerSubChoose(i)
		return
	}
}

// explorerSubRevealFocus 把键盘焦点项滚入子菜单可视区。
func (d *nativeWindow) explorerSubRevealFocus() {
	m := &d.explorerMenu
	if m.subHwnd == 0 || m.subMaxScroll <= 0 || m.subFocus < 0 {
		return
	}
	rects := d.subItemRects()
	if m.subFocus >= len(rects) || rects[m.subFocus] == (wapi.RECT{}) {
		return
	}
	r := rects[m.subFocus]
	top := d.px(4)
	bottom := m.subRect.Bottom - d.px(4)
	switch {
	case r.Top < top:
		m.subScroll = max(0, m.subScroll-int(top-r.Top))
	case r.Bottom > bottom:
		m.subScroll = min(m.subMaxScroll, m.subScroll+int(r.Bottom-bottom))
	}
}

// subItemRects 计算二级菜单项矩形（与主菜单同布局）。
func (d *nativeWindow) subItemRects() []wapi.RECT {
	m := &d.explorerMenu
	rects := make([]wapi.RECT, len(m.subItems))
	y := d.px(menuPadding) - int32(m.subScroll)
	for i, it := range m.subItems {
		if it.sep {
			rects[i] = wapi.RECT{}
			y += d.px(menuSeparator)
			continue
		}
		if it.section {
			rects[i] = wapi.RECT{}
			y += d.px(menuSectionHeight)
			continue
		}
		rects[i] = box(d.px(4), y, m.subRect.Right-d.px(8), d.px(menuRowHeight))
		y += d.px(menuRowHeight)
	}
	return rects
}

// menuPointerInside 判断光标是否仍在指定级联菜单窗口内；用于主/子菜单
// 之间移动时保留父项高亮，并区分“移入子菜单”和“完全离开”。
func (d *nativeWindow) menuPointerInside(hwnd uintptr) bool {
	if d == nil || hwnd == 0 {
		return false
	}
	var pt wapi.POINT
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return false
	}
	var rect wapi.RECT
	if !wapi.GetWindowRect(hwnd, &rect) {
		return false
	}
	return inside(rect, pt.X, pt.Y)
}

// scheduleExplorerSubmenuClose 鼠标离开主菜单后延迟关闭子菜单（Safe Triangle 宽限）。
func (d *nativeWindow) scheduleExplorerSubmenuClose() {
	m := &d.explorerMenu
	if m.subHwnd == 0 {
		return
	}
	if m.closeTimer != nil {
		m.closeTimer.Stop()
	}
	m.closeTimer = time.AfterFunc(200*time.Millisecond, func() {
		d.postToUI(func() {
			if !d.explorerMenu.open || d.explorerMenu.subHwnd == 0 {
				return
			}
			var cur wapi.POINT
			getCursorPos.Call(uintptr(unsafe.Pointer(&cur)))
			var sub wapi.RECT
			wapi.GetWindowRect(d.explorerMenu.subHwnd, &sub)
			if !inside(sub, cur.X, cur.Y) {
				d.closeExplorerSubmenu()
			}
		})
	})
}

var getCursorPos = user32.NewProc("GetCursorPos")

// explorerSubChoose 执行二级菜单项。
func (d *nativeWindow) explorerSubChoose(index int) {
	m := &d.explorerMenu
	if index < 0 || index >= len(m.subItems) || m.subItems[index].sep || m.subItems[index].disabled {
		return
	}
	// 子菜单也走"先关菜单、再异步执行"的统一派发。
	m.items = m.subItems
	d.explorerMenuDispatch(index)
}

// openContextMenu 统一入口：关闭其它浮层后弹出通用单行菜单。
func (d *nativeWindow) openContextMenu(items []explorerMenuEntry, x, y int32, onChoose func(kind string)) {
	d.openTitledContextMenu("", items, x, y, onChoose)
}

func (d *nativeWindow) openTitledContextMenu(title string, items []explorerMenuEntry, x, y int32, onChoose func(kind string)) {
	d.openTitledContextMenuAt(title, items, x, y, onChoose, nil)
}

func (d *nativeWindow) openTitledContextMenuAt(title string, items []explorerMenuEntry, x, y int32, onChoose func(kind string), anchor *wapi.RECT, opts ...menuPlacement) {
	if d == nil || len(items) == 0 {
		return
	}
	place := menuPlacement{}
	if len(opts) > 0 {
		place = opts[0]
	}
	if d.hwnd == 0 {
		// 离屏渲染保留与原生菜单相同的内容、选择回调和初始焦点。
		state := explorerMenuState{open: true, header: title, items: items, hover: -1, focus: -1, subParent: -1, onChoose: onChoose}
		if anchor != nil {
			state.anchor, state.anchorSet = *anchor, true
			state.anchorUp, state.anchorAlignLeft = place.upward, place.alignLeft
			w, h := d.menuApproxSize(items, title)
			if aw := anchor.Right - anchor.Left; aw > w {
				w = aw
			}
			work := d.workAreaAtPoint(anchor.Right-1, anchor.Bottom-1)
			rect := fitDropdownMenuPlaced(*anchor, w, h, work, d.px(8), d.px(2), place)
			state.x, state.y = rect.Left, rect.Top
			state.rect = box(0, 0, rect.Right-rect.Left, rect.Bottom-rect.Top)
		}
		d.explorerMenu = state
		return
	}
	d.dismissSQLCompletion()
	if d.toolPopup.open {
		d.closeToolPopup()
	}
	d.closeMenuPopup()
	s := d.app.currentSession()
	if s == nil {
		s = &session{id: -1, view: defaultView()}
	}
	d.showExplorerMenuPopupAtPlaced(s, "", "", items, title, x, y, anchor, place)
	d.explorerMenu.onChoose = onChoose
}

// submenuScreenRect 计算二级子菜单的屏幕矩形：贴父项右侧，越界自动翻转/贴底。
func submenuScreenRect(menuScreen, itemLocal wapi.RECT, w, h int32, work wapi.RECT, gap int32) wapi.RECT {
	x := menuScreen.Right - gap
	y := menuScreen.Top + itemLocal.Top
	if x+w > work.Right {
		x = menuScreen.Left - w + gap
	}
	if x < work.Left {
		x = work.Left
	}
	if y+h > work.Bottom {
		y = work.Bottom - h
	}
	if y < work.Top {
		y = work.Top
	}
	return wapi.RECT{Left: x, Top: y, Right: x + w, Bottom: y + h}
}

// monitorWorkArea 返回坐标 (x,y) 所在显示器的工作区。
//
// 关键 ABI 细节：Win32 `MonitorFromPoint(POINT pt, DWORD flags)` 的 POINT 是
// **按值**传入的两个 32 位整数；历史实现传 `unsafe.Pointer(&pt)` 会把内存地址
// 当成坐标，导致多屏（尤其负坐标副屏）命中到错误显示器。这里改用
// `MonitorFromRect(&RECT{x,y,x+1,y+1}, MONITOR_DEFAULTTONEAREST)`：
// 指针传参在 32/64 位 Windows 上 ABI 一致，且天然支持负坐标。
// 坐标异常（rect 查询失败）时回退 `MonitorFromWindow(fallback, ...)`。
func monitorWorkArea(x, y int32, fallback uintptr) wapi.RECT {
	probe := wapi.RECT{Left: x, Top: y, Right: x + 1, Bottom: y + 1}
	mon, _, _ := monitorFromRect.Call(uintptr(unsafe.Pointer(&probe)), 2 /*MONITOR_DEFAULTTONEAREST*/)
	if mon == 0 && fallback != 0 {
		mon, _, _ = monitorFromWindow.Call(fallback, 2)
	}
	if mon == 0 {
		return wapi.RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1080}
	}
	mi := monitorInfoW{CbSize: uint32(unsafe.Sizeof(monitorInfoW{}))}
	if ok, _, _ := getMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
		return mi.RcWork
	}
	return wapi.RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1080}
}

// workAreaAt 返回坐标所在显示器的工作区（无窗口上下文时使用）。
func workAreaAt(x, y int32) wapi.RECT { return monitorWorkArea(x, y, 0) }

// workAreaAtPoint 返回坐标所在显示器的工作区，坐标异常时回退到主窗口所在屏幕。
func (d *nativeWindow) workAreaAtPoint(x, y int32) wapi.RECT {
	var hwnd uintptr
	if d != nil {
		hwnd = d.hwnd
	}
	return monitorWorkArea(x, y, hwnd)
}

// explorerMenuHeader 顶部目标标题：连接 · 方言 / 库 / 表 · 名称 等。
func (d *nativeWindow) explorerMenuHeader(n *explorerNode) string {
	if n == nil {
		return ""
	}
	kind := n.entry.Kind
	switch {
	case n.id == explorerRootID(n.asset):
		driver := "PostgreSQL"
		if a := d.app.assetFor(n.asset); a != nil {
			driver = a.driver
		}
		return n.label + " · " + driver
	case kind == browse.ExplorerDatabase:
		return n.label
	case kind == browse.ExplorerSchema:
		return n.label
	case kind == browse.ExplorerTable:
		return "表 · " + n.label
	case kind == browse.ExplorerView:
		return "视图 · " + n.label
	case kind == browse.ExplorerProcedure:
		return "存储过程 · " + n.label
	case kind == browse.ExplorerFunction:
		return "函数 · " + n.label
	case kind == browse.ExplorerColumn:
		return "列 · " + n.label
	}
	if n.label == "表" || n.label == "视图" || n.label == "函数" || n.label == "存储过程" || n.label == "列" {
		return categoryMenuHeader(n)
	}
	return n.label
}

// categoryMenuHeader 只在目录已完成加载且数量可信时拼接数量；未加载、
// 加载中或数量未知时仅显示分类名，绝不显示误导性的“· 0 个”。
func categoryMenuHeader(n *explorerNode) string {
	if n == nil {
		return ""
	}
	label := n.label
	if !n.loaded || n.load != "" || n.total < 0 {
		return label
	}
	count := n.total
	if count == 0 {
		if len(n.children) == 0 {
			return label + " · 空"
		}
		// 已有子节点但总数仍为 0，说明分页总数未知，不能把当前页数量
		// 冒充真实总数。
		return label
	}
	return label + " · " + strconv.FormatInt(count, 10) + " 个"
}

// menuItemRectAt 返回主菜单第 index 项的行矩形。
// 优先用绘制期登记的 itemRects；若尚未绘制（或绘制被裁剪成 nil），
// 按与 paintMenuAt 完全一致的规则即时计算，绝不让子菜单因空切片 panic 而打不开。
func (d *nativeWindow) menuItemRectAt(index int) wapi.RECT {
	m := &d.explorerMenu
	if index < 0 || index >= len(m.items) {
		return wapi.RECT{}
	}
	if index < len(m.itemRects) && m.itemRects[index] != (wapi.RECT{}) {
		return m.itemRects[index]
	}
	y := m.rect.Top + d.px(menuPadding)
	if m.header != "" {
		y += d.px(menuHeaderHeight)
	}
	y += -int32(m.scroll)
	for i := 0; i <= index && i < len(m.items); i++ {
		it := m.items[i]
		if it.sep {
			y += d.px(menuSeparator)
			continue
		}
		if it.section {
			y += d.px(menuSectionHeight)
			continue
		}
		if i == index {
			return box(m.rect.Left+d.px(4), y, m.rect.Right-m.rect.Left-d.px(8), d.px(menuRowHeight))
		}
		y += d.px(menuRowHeight)
	}
	return wapi.RECT{}
}

// Align to the control edge, retaining scrolling when neither side has enough space.
func fitDropdownMenu(anchor wapi.RECT, w, h int32, work wapi.RECT, margin, gap int32) wapi.RECT {
	if blockedRect(work) {
		return box(anchor.Right-w, anchor.Bottom+gap, w, h)
	}
	left, right := work.Left+margin, work.Right-margin
	above, below := anchor.Top-gap-work.Top-margin, work.Bottom-margin-anchor.Bottom-gap
	w = min(w, max(0, right-left))
	x := max(left, min(right-w, anchor.Right-w))
	if below < h && above > below {
		h = min(h, max(0, above))
		return box(x, anchor.Top-gap-h, w, h)
	}
	return box(x, anchor.Bottom+gap, w, min(h, max(0, below)))
}

// fitDropdownMenuPlaced 在 fitDropdownMenu 基础上支持强制向上展开或左对齐。
func fitDropdownMenuPlaced(anchor wapi.RECT, w, h int32, work wapi.RECT, margin, gap int32, place menuPlacement) wapi.RECT {
	if !place.upward && !place.alignLeft {
		return fitDropdownMenu(anchor, w, h, work, margin, gap)
	}
	if blockedRect(work) {
		return box(anchor.Right-w, anchor.Bottom+gap, w, h)
	}
	left, right := work.Left+margin, work.Right-margin
	w = min(w, max(0, right-left))
	x := max(left, min(right-w, anchor.Right-w))
	if place.alignLeft {
		x = max(left, min(right-w, anchor.Left))
	}
	if place.upward {
		above := max(0, anchor.Top-gap-work.Top-margin)
		h = min(h, above)
		return box(x, anchor.Top-gap-h, w, h)
	}
	below := max(0, work.Bottom-margin-anchor.Bottom-gap)
	return box(x, anchor.Bottom+gap, w, min(h, below))
}
