package main

// snippet_manager_windows.go · 「SQL 快捷输入」管理弹窗。

import (
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"

	"opstool/internal/sqlstore"
)

const (
	snippetMgrWidth  = 640
	snippetMgrHeight = 520
)

type snippetManagerState struct {
	open          bool
	hwnd          uintptr
	width         int32
	height        int32
	hover         snippetManagerAction
	filter        string
	scroll        int32
	filterHwnd    uintptr
	filterHover   bool
	scrollBar     SlimScrollBarCore
	scrollPressed bool
	pressed       snippetManagerAction
	shadowHwnd    uintptr
	selectedID    string
}

type snippetManagerAction struct {
	kind, itemID string
}

type snippetManagerLayout struct {
	header, icon, title, count, closeR wapi.RECT
	hint                               wapi.RECT
	filterShell, addBtn                wapi.RECT
	list, emptyHint                    wapi.RECT
	footer, footerNote, closeBtn       wapi.RECT
}

var (
	snippetManagerClassOnce sync.Once
	snippetManagerClassOK   bool
	snippetManagerOwners    sync.Map
)

func ensureSnippetManagerClass(instance uintptr) bool {
	snippetManagerClassOnce.Do(func() {
		name, err := syscall.UTF16PtrFromString("OpsToolSnippetManager")
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{
			CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
			Style:         0x0008,
			LpfnWndProc:   syscall.NewCallback(snippetManagerProc),
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			snippetManagerClassOK = true
		}
	})
	return snippetManagerClassOK
}

// snippetManagerComputeLayout 纯函数：640×520 逻辑布局（d.px 缩放）。
func (d *nativeWindow) snippetManagerLayout() snippetManagerLayout {
	px := d.px
	w, h := d.snippetMgr.width, d.snippetMgr.height
	var l snippetManagerLayout
	l.header = box(0, 0, w, px(56))
	l.icon = box(px(20), px(16), px(24), px(24))
	l.title = box(px(52), px(12), w-px(160), px(24))
	l.count = box(w-px(112), px(15), px(56), px(20))
	l.closeR = box(w-px(40), px(14), px(26), px(26))
	l.hint = box(px(20), px(60), w-px(40), px(44))
	l.filterShell = box(px(20), px(110), w-px(20)-px(112), px(32))
	l.addBtn = box(w-px(20)-px(92), px(110), px(92), px(32))
	l.list = box(px(20), px(154), w-px(40), h-px(154)-px(64))
	l.emptyHint = box(l.list.Left, l.list.Top+(l.list.Bottom-l.list.Top)/2-px(10), l.list.Right-l.list.Left, px(20))
	l.footer = box(0, h-px(56), w, px(56))
	l.footerNote = box(px(20), h-px(38), w-px(160), px(18))
	l.closeBtn = box(w-px(20)-px(88), h-px(44), px(88), px(30))
	return l
}

// openSnippetManager 打开独立管理弹窗（不切换左侧对象树页签）。
func (d *nativeWindow) openSnippetManager() {
	if d == nil || d.hwnd == 0 {
		return
	}
	if d.shortcutStoreErr != nil {
		d.setToast("无法读取 SQL 快捷输入：" + d.shortcutStoreErr.Error())
		return
	}
	if d.snippetMgr.open {
		target := d.snippetMgr.hwnd
		if d.snippetDlg.owner == target {
			target = d.snippetDlg.hwnd
		} else if d.snippetConfirm.owner == target {
			target = d.snippetConfirm.hwnd
		}
		wapi.SetForegroundWindow(target)
		return
	}
	if !ensureSnippetManagerClass(d.instance) {
		return
	}
	d.ensureMainWindowVisibleForModal()
	d.closeContextMenu()
	d.dismissSQLCompletion()
	d.clearToast()
	w, h := d.px(snippetMgrWidth), d.px(snippetMgrHeight)
	rect := d.snippetManagerCenter(w, h)
	x, y := clampRectToMonitorWork(d.hwnd, rect.Left, rect.Top, w, h)
	rect = box(x, y, w, h)
	hwnd := wapi.CreateWindowEx(modalWindowExStyle(), "OpsToolSnippetManager", "SQL 快捷输入",
		xcc.WS_POPUP|xcc.WS_CLIPCHILDREN, rect.Left, rect.Top, w, h, d.modalOwnerHWND(), 0, d.instance, 0)
	if hwnd == 0 {
		return
	}
	disableWindowTransitions(hwnd)
	d.snippetMgr = snippetManagerState{open: true, hwnd: hwnd, width: w, height: h}
	snippetManagerOwners.Store(hwnd, d)
	d.snippetManagerCreateFilter(hwnd)
	applyPopupRegion(hwnd, w, h, d.px(10))
	procEnableWindow.Call(d.hwnd, 0)
	d.showModalFirstFrame(hwnd, rect.Left, rect.Top, w, h, d.paintSnippetManager)
	if edit := d.snippetMgr.filterHwnd; edit != 0 {
		procRedrawWindow.Call(edit, 0, 0, popupRdwInvalidate|popupRdwErase|popupRdwUpdateNow)
	}
	d.snippetMgr.shadowHwnd = d.showFloatingShadow(hwnd, d.px(RadiusModal))
	wapi.SetForegroundWindow(hwnd)
	d.invalidate()
}

// snippetManagerCenter 优先相对主窗居中，上屏前再由调用方钳位到显示器工作区。
func (d *nativeWindow) snippetManagerCenter(w, h int32) wapi.RECT {
	var owner wapi.RECT
	if !wapi.GetWindowRect(d.hwnd, &owner) {
		owner = monitorInfo(d.hwnd).RcWork
	}
	return box(owner.Left+(owner.Right-owner.Left-w)/2, owner.Top+(owner.Bottom-owner.Top-h)/2, w, h)
}

// snippetManagerCount 返回当前片段条数。
func (d *nativeWindow) snippetManagerCount() int {
	if d == nil || d.shortcutStore == nil {
		return 0
	}
	n := 0
	for _, it := range d.shortcutStore.Items() {
		if it.Kind == sqlstore.FavoriteKindSnippet {
			n++
		}
	}
	return n
}

// paintSnippetManager 绘制快捷输入管理弹窗。
func (d *nativeWindow) paintSnippetManager(dc uintptr) {
	p, pal, px := d.painter, d.settingsPalette(), d.px
	l := d.snippetManagerLayout()
	w, h := d.snippetMgr.width, d.snippetMgr.height
	p.fillRect(dc, box(0, 0, w, h), pal.surface)
	// Header
	p.fillRect(dc, l.header, pal.nav)
	drawCrispHLine(p, dc, 0, l.header.Bottom-1, w, pal.border)
	aaFillRoundRect(dc, p, l.icon, px(6), pal.accentSoft)
	p.textCenter(dc, l.icon, p.status, pal.accent, "⚡")
	p.textLeft(dc, l.title, p.panelTitle, pal.text, "SQL 快捷输入")
	aaFillRoundRect(dc, p, l.count, px(10), pal.nav)
	p.textCenter(dc, l.count, p.status, pal.text3, itoaSmall(d.snippetManagerCount())+" 条")
	aaFillRoundRect(dc, p, l.closeR, px(6),
		condColor(d.snippetMgr.hover.kind == "close", pal.divider, pal.nav))
	p.textCenter(dc, l.closeR, p.body, pal.text3, "✕")
	// 引导条
	p.fillRect(dc, l.hint, pal.nav)
	p.textLeft(dc, box(l.hint.Left, l.hint.Top, l.hint.Right-l.hint.Left, px(18)),
		p.status, pal.text3, "在编辑器中输入短语后按 [Tab] 展开为对应语句（大小写不敏感；未命中时 Tab 仍为缩进）。")
	p.textLeft(dc, box(l.hint.Left, l.hint.Top+px(20), l.hint.Right-l.hint.Left, px(18)),
		p.status, pal.text3, "支持 $CURSOR 定位光标、$DATE 插入当天日期，短语保存在本机。")
	// 操作栏（占位：筛选框外壳 + 新增按钮）
	aaFillRoundRect(dc, p, l.filterShell, px(6), d.modalFieldFill())
	aaStrokeRoundRect(dc, p, l.filterShell, px(6), pal.border, 1)
	// 占位提示由原生 EDIT 的 EM_SETCUEBANNER 负责（避免被 EDIT 遮挡只剩半个字）。
	aaFillRoundRect(dc, p, l.addBtn, px(6), pal.accent)
	p.textCenter(dc, l.addBtn, p.status, pal.onFill, "＋ 新增")
	// 列表
	aaStrokeRoundRect(dc, p, l.list, px(8), pal.border, 1)
	d.paintSnippetManagerList(dc, l, pal)
	// Footer
	drawCrispHLine(p, dc, 0, l.footer.Top, w, pal.border)
	p.textLeft(dc, l.footerNote, p.status, pal.text3, "快捷输入独立保存在本机")
	aaStrokeRoundRect(dc, p, l.closeBtn, px(6), pal.border, 1)
	p.textCenter(dc, l.closeBtn, p.status, pal.text3, "关闭")
}

// condColor 三目颜色选择。
// setSnippetManagerChromeVisible 同步显隐管理弹窗主窗、阴影与筛选框，避免子窗叠层穿模。
func (d *nativeWindow) setSnippetManagerChromeVisible(visible bool) {
	flag := xcc.SW_HIDE
	if visible {
		flag = xcc.SW_SHOW
	}
	m := d.snippetMgr
	if m.hwnd != 0 && wapi.IsWindow(m.hwnd) {
		wapi.ShowWindow(m.hwnd, flag)
	}
	if m.filterHwnd != 0 && wapi.IsWindow(m.filterHwnd) {
		wapi.ShowWindow(m.filterHwnd, flag)
	}
	if m.shadowHwnd != 0 && wapi.IsWindow(m.shadowHwnd) {
		wapi.ShowWindow(m.shadowHwnd, flag)
	}
	if visible {
		invalidatePopup(m.hwnd, nil)
	}
}

func condColor(cond bool, yes, no uint32) uint32 {
	if cond {
		return yes
	}
	return no
}

// snippetManagerHit binds a row action to a stable snippet ID for mouse-up.
func (d *nativeWindow) snippetManagerHit(x, y int32) snippetManagerAction {
	l := d.snippetManagerLayout()
	switch {
	case insideRect(l.closeR, x, y):
		return snippetManagerAction{kind: "close"}
	case insideRect(l.addBtn, x, y):
		return snippetManagerAction{kind: "add"}
	case insideRect(l.closeBtn, x, y):
		return snippetManagerAction{kind: "footer-close"}
	case insideRect(l.filterShell, x, y):
		return snippetManagerAction{kind: "filter"}
	}
	if insideRect(l.list, x, y) {
		items := d.snippetManagerVisibleItems()
		if row, kind := snippetManagerActionAt(l.list, d.snippetMgr.scroll, d.dpi, len(items), x, y); row >= 0 {
			return snippetManagerAction{kind: kind, itemID: items[row].ID}
		}
	}
	return snippetManagerAction{}
}

// closeSnippetManager 关闭并恢复主窗（任何路径都幂等）。
func (d *nativeWindow) closeSnippetManager() {
	if d == nil || !d.snippetMgr.open {
		return
	}
	hwnd := d.snippetMgr.hwnd
	shadow := d.snippetMgr.shadowHwnd
	dropped := uint64(max(0, d.snippetMgr.width)) * uint64(max(0, d.snippetMgr.height)) * 4
	d.snippetMgr.open = false
	fg := wapi.GetForegroundWindow()
	restore := fg == hwnd || fg != 0 && (fg == d.snippetConfirm.hwnd || d.snippetDlg.owner == hwnd && fg == d.snippetDlg.hwnd)
	d.closeSnippetConfirm()
	if d.snippetDlg.owner == hwnd {
		d.closeSnippetDialog()
	}
	d.snippetManagerDestroyFilter()
	d.releaseFieldBrush()
	d.snippetMgr = snippetManagerState{}
	if d.hwnd != 0 {
		procEnableWindow.Call(d.hwnd, 1)
	}
	if hwnd != 0 {
		snippetManagerOwners.Delete(hwnd)
		procDestroyWindow.Call(hwnd)
		releasePopupBuffer(hwnd)
	}
	if shadow != 0 {
		procDestroyWindow.Call(shadow)
	}
	d.memoryDropped(dropped, true)
	if d.hwnd != 0 {
		if restore && wapi.IsWindowVisible(d.hwnd) {
			wapi.SetForegroundWindow(d.hwnd)
			d.restoreFocus()
		}
		d.invalidate()
	}
}

func snippetManagerProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := snippetManagerOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0133, 0x0138: // WM_CTLCOLOREDIT / WM_CTLCOLORSTATIC
		if d != nil && lParam != 0 && lParam == d.snippetMgr.filterHwnd {
			setTextColor.Call(wParam, colorRef(d.painter.col().Text))
			gdiSetBkColor.Call(wParam, colorRef(d.modalFieldFill()))
			return d.modalFieldBrush()
		}
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F: // WM_PAINT
		var ps paintStruct
		dc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if d != nil && dc != 0 {
			w, h := d.snippetMgr.width, d.snippetMgr.height
			p := func(mem uintptr) { d.paintSnippetManager(mem) }
			popupPaintBuffered(hwnd, dc, w, h, p)
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0020: // WM_SETCURSOR
		if d != nil {
			if cur := snippetManagerCursor(d.snippetMgr.hover.kind); cur != 0 {
				procSetCursor.Call(cur)
				return 1
			}
		}
		ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	case 0x0200: // WM_MOUSEMOVE
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			if d.snippetMgr.scrollPressed {
				if changed, pos := d.snippetMgr.scrollBar.OnMouseMove(int(x), int(y)); changed {
					l := d.snippetManagerLayout()
					d.snippetMgr.scroll = snippetManagerScrollClamp(int32(pos),
						int32(len(d.snippetManagerVisibleItems()))*d.px(snippetMgrRowHeight), l.list.Bottom-l.list.Top)
					invalidatePopup(hwnd, nil)
				}
				return 0
			}
			hover := d.snippetManagerHit(x, y)
			if hover != d.snippetMgr.hover {
				d.snippetMgr.hover = hover
				invalidatePopup(hwnd, nil)
			}
			trackPopupLeave(hwnd)
		}
		return 0
	case wmMouseLeave:
		if d != nil {
			d.snippetMgr.hover = snippetManagerAction{}
			invalidatePopup(hwnd, nil)
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if d != nil {
			m := &d.snippetMgr
			pressed, scrolling := m.pressed, m.scrollPressed
			m.pressed = snippetManagerAction{}
			m.scrollPressed = false
			m.scrollBar.OnMouseUp()
			releaseSnippetMouse(hwnd)
			if !scrolling && pressed.kind != "" && pressed == d.snippetManagerHit(msgX(lParam), msgY(lParam)) {
				d.snippetManagerClick(pressed)
			}
		}
		return 0
	case 0x0201: // WM_LBUTTONDOWN
		if d != nil && !d.snippetConfirm.open && !d.snippetDlg.open {
			d.snippetManagerMouseDown(hwnd, msgX(lParam), msgY(lParam))
		}
		return 0
	case 0x0203: // WM_LBUTTONDBLCLK
		if d != nil {
			d.snippetMgr.pressed = snippetManagerAction{}
			releaseSnippetMouse(hwnd)
			if hit := d.snippetManagerHit(msgX(lParam), msgY(lParam)); hit.kind == "row" {
				d.snippetManagerClick(snippetManagerAction{kind: "edit", itemID: hit.itemID})
			}
		}
		return 0
	case wmCaptureChanged:
		if d != nil {
			d.snippetMgr.pressed = snippetManagerAction{}
			d.snippetMgr.scrollPressed = false
			d.snippetMgr.scrollBar.OnMouseUp()
		}
		return 0
	case 0x020A: // WM_MOUSEWHEEL
		if d != nil {
			delta := int32(int16(uint16(wParam >> 16)))
			l := d.snippetManagerLayout()
			items := d.snippetManagerVisibleItems()
			d.snippetMgr.scroll = snippetManagerScrollClamp(d.snippetMgr.scroll-delta*d.px(20)/120,
				int32(len(items))*d.px(snippetMgrRowHeight), l.list.Bottom-l.list.Top)
			invalidatePopup(hwnd, nil)
			return 0
		}
	case 0x0100: // WM_KEYDOWN
		if wParam == vkEscape {
			if d != nil {
				d.closeSnippetManager()
			}
			return 0
		}
	case 0x0010: // WM_CLOSE
		if d != nil {
			d.closeSnippetManager()
			return 0
		}
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

var ()

// snippetManagerCursor 返回命中项对应的光标（按钮手型，其余箭头）。
func snippetManagerCursor(hit string) uintptr {
	cur, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
	switch hit {
	case "close", "add", "footer-close", "copy", "edit", "del", "cancel", "delete", "row":
		cur, _, _ = procLoadCursorW.Call(0, 32649) // IDC_HAND
	case "filter":
		cur, _, _ = procLoadCursorW.Call(0, 32513) // IDC_IBEAM
	}
	return cur
}

func captureSnippetMouse(hwnd uintptr) bool {
	procSetCapture.Call(hwnd)
	current, _, _ := getCapture.Call()
	return current == hwnd
}

func releaseSnippetMouse(hwnd uintptr) {
	if current, _, _ := getCapture.Call(); current == hwnd {
		procReleaseCapture.Call()
	}
}
