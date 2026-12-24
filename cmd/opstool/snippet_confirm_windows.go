package main

// snippet_confirm_windows.go · 删除片段的轻量自绘确认框。
//
// 作为管理窗的 owned popup，确认后原地刷新列表。

import (
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
)

const (
	snippetConfirmW = 380
	snippetConfirmH = 170
)

type snippetConfirmState struct {
	open       bool
	hwnd       uintptr
	owner      uintptr
	focus      uintptr
	itemID     string
	label      string
	hover      string
	pressed    string
	shadowHwnd uintptr
}

var (
	snippetConfirmClassOK bool
	snippetConfirmOwners  sync.Map
)

func ensureSnippetConfirmClass(instance uintptr) bool {
	if snippetConfirmClassOK {
		return true
	}
	name, err := syscall.UTF16PtrFromString("OpsToolSnippetConfirm")
	if err != nil {
		return false
	}
	wc := wapi.WNDCLASSEX{
		CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
		Style:         0x0008,
		LpfnWndProc:   syscall.NewCallback(snippetConfirmProc),
		HInstance:     instance,
		LpszClassName: uintptr(unsafe.Pointer(name)),
	}
	if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
		snippetConfirmClassOK = true
	}
	return snippetConfirmClassOK
}

// snippetConfirmLayout 返回确认框内按钮与文本矩形。
func (d *nativeWindow) snippetConfirmLayout() (title, msg, cancelR, delR wapi.RECT) {
	px := d.px
	w, h := d.px(snippetConfirmW), d.px(snippetConfirmH)
	title = box(px(20), px(16), w-px(40), px(22))
	msg = box(px(20), px(46), w-px(40), px(44))
	btnW, btnH := px(88), px(30)
	delR = box(w-px(20)-btnW, h-px(20)-btnH, btnW, btnH)
	cancelR = box(delR.Left-px(8)-btnW, delR.Top, btnW, btnH)
	return
}

// openSnippetConfirm 以列表弹窗为 owner 打开确认框（列表保持可见）。
func (d *nativeWindow) openSnippetConfirm(label, id string) {
	if d == nil || !d.snippetMgr.open || !ensureSnippetConfirmClass(d.instance) {
		return
	}
	d.closeSnippetConfirm()
	d.ensureMainWindowVisibleForModal()
	w, h := d.px(snippetConfirmW), d.px(snippetConfirmH)
	owner := d.snippetMgr.hwnd
	if owner != 0 {
		if isWindowMinimized(owner) {
			wapi.ShowWindow(owner, xcc.SW_RESTORE)
		} else if !wapi.IsWindowVisible(owner) {
			wapi.ShowWindow(owner, xcc.SW_SHOW)
		}
	}
	focus, _, _ := settingsGetFocus.Call()
	var ok wapi.RECT
	wapi.GetWindowRect(owner, &ok)
	x := ok.Left + (ok.Right-ok.Left-w)/2
	y := ok.Top + (ok.Bottom-ok.Top-h)/2
	x, y = clampRectToMonitorWork(d.hwnd, x, y, w, h)
	hwnd := wapi.CreateWindowEx(xcc.WS_EX_TOOLWINDOW, "OpsToolSnippetConfirm", "删除 SQL 片段",
		xcc.WS_POPUP|xcc.WS_CLIPCHILDREN, x, y, w, h, owner, 0, d.instance, 0)
	if hwnd == 0 {
		return
	}
	disableWindowTransitions(hwnd)
	d.snippetConfirm = snippetConfirmState{open: true, hwnd: hwnd, owner: owner, focus: focus, itemID: id, label: label}
	snippetConfirmOwners.Store(hwnd, d)
	applyPopupRegion(hwnd, w, h, d.px(10))
	procEnableWindow.Call(owner, 0)
	d.showModalFirstFrame(hwnd, x, y, w, h, d.paintSnippetConfirm)
	d.snippetConfirm.shadowHwnd = d.showFloatingShadow(hwnd, d.px(RadiusModal))
	wapi.SetForegroundWindow(hwnd)
	wapi.SetFocus(hwnd)
}

// paintSnippetConfirm 绘制确认框（与主界面同字体/间距，双主题）。
func (d *nativeWindow) paintSnippetConfirm(dc uintptr) {
	p, pal, px := d.painter, d.settingsPalette(), d.px
	w, h := d.px(snippetConfirmW), d.px(snippetConfirmH)
	p.fillRect(dc, box(0, 0, w, h), pal.surface)
	aaStrokeRoundRect(dc, p, box(0, 0, w, h), px(10), pal.border, 1)
	title, msg, cancelR, delR := d.snippetConfirmLayout()
	p.textLeft(dc, title, p.panelTitle, pal.text, "删除 SQL 片段")
	p.textLeft(dc, box(msg.Left, msg.Top, msg.Right-msg.Left, px(20)), p.body, pal.text3,
		"确定删除片段「"+d.snippetConfirm.label+"」吗？")
	p.textLeft(dc, box(msg.Left, msg.Top+px(22), msg.Right-msg.Left, px(20)), p.status, pal.text3,
		"删除后不可恢复，短语将从本机移除。")
	// 取消（默认焦点，主按钮样式弱化）
	fill := pal.surface
	if d.snippetConfirm.hover == "cancel" {
		fill = pal.nav
	}
	aaFillRoundRect(dc, p, cancelR, px(6), fill)
	aaStrokeRoundRect(dc, p, cancelR, px(6), pal.border, 1)
	p.textCenter(dc, cancelR, p.status, pal.text, "取消")
	// 删除（危险红）
	delFill := themeDeleteButton
	if d.snippetConfirm.hover == "delete" {
		delFill = themeDeleteButtonHover
	}
	aaFillRoundRect(dc, p, delR, px(6), delFill)
	p.textCenter(dc, delR, p.status, themeWhite, "删除")
}

// snippetConfirmHit 返回按钮命中。
func (d *nativeWindow) snippetConfirmHit(x, y int32) string {
	_, _, cancelR, delR := d.snippetConfirmLayout()
	switch {
	case insideRect(cancelR, x, y):
		return "cancel"
	case insideRect(delR, x, y):
		return "delete"
	}
	return ""
}

// closeSnippetConfirm 关闭确认框（不影响列表弹窗）。
func (d *nativeWindow) closeSnippetConfirm() {
	if d == nil || !d.snippetConfirm.open {
		return
	}
	m := d.snippetConfirm
	d.snippetConfirm = snippetConfirmState{}
	restore := wapi.GetForegroundWindow() == m.hwnd
	if m.owner != 0 && wapi.IsWindow(m.owner) {
		procEnableWindow.Call(m.owner, 1)
	}
	if m.hwnd != 0 {
		snippetConfirmOwners.Delete(m.hwnd)
		procDestroyWindow.Call(m.hwnd)
		releasePopupBuffer(m.hwnd)
	}
	if m.shadowHwnd != 0 {
		procDestroyWindow.Call(m.shadowHwnd)
	}
	d.memoryDropped(uint64(d.px(snippetConfirmW)*d.px(snippetConfirmH)*4), false)
	if restore {
		restoreSnippetFocus(m.owner, m.focus)
	}
	if d.snippetMgr.open {
		invalidatePopup(d.snippetMgr.hwnd, nil)
	}
}

// acceptSnippetConfirm 执行删除并原地刷新列表。
func (d *nativeWindow) acceptSnippetConfirm() {
	id := d.snippetConfirm.itemID
	d.closeSnippetConfirm()
	if id == "" || d.shortcutStore == nil {
		return
	}
	if err := d.shortcutStore.Remove(id); err != nil {
		d.setToast("删除失败：" + err.Error())
		return
	}
	// 原地刷新：列表弹窗不销毁，只重算滚动并重绘。
	l := d.snippetManagerLayout()
	items := d.snippetManagerVisibleItems()
	d.snippetMgr.scroll = snippetManagerScrollClamp(d.snippetMgr.scroll,
		int32(len(items))*d.px(snippetMgrRowHeight), l.list.Bottom-l.list.Top)
	if d.snippetMgr.hwnd != 0 {
		invalidatePopup(d.snippetMgr.hwnd, nil)
	}
	d.setToast("已删除片段")
}

func snippetConfirmProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := snippetConfirmOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F: // WM_PAINT
		var ps paintStruct
		dc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if d != nil && dc != 0 {
			popupPaintBuffered(hwnd, dc, d.px(snippetConfirmW), d.px(snippetConfirmH),
				func(mem uintptr) { d.paintSnippetConfirm(mem) })
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0020: // WM_SETCURSOR
		if d != nil {
			if cur := snippetManagerCursor(d.snippetConfirm.hover); cur != 0 {
				procSetCursor.Call(cur)
				return 1
			}
		}
		ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	case 0x0200: // WM_MOUSEMOVE
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			hover := d.snippetConfirmHit(x, y)
			if hover != d.snippetConfirm.hover {
				d.snippetConfirm.hover = hover
				invalidatePopup(hwnd, nil)
			}
			trackPopupLeave(hwnd)
		}
		return 0
	case wmMouseLeave:
		if d != nil {
			d.snippetConfirm.hover = ""
			invalidatePopup(hwnd, nil)
		}
		return 0
	case 0x0201: // WM_LBUTTONDOWN
		if d != nil {
			if hit := d.snippetConfirmHit(msgX(lParam), msgY(lParam)); hit != "" && captureSnippetMouse(hwnd) {
				d.snippetConfirm.pressed = hit
			}
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if d != nil {
			pressed := d.snippetConfirm.pressed
			d.snippetConfirm.pressed = ""
			releaseSnippetMouse(hwnd)
			if pressed == d.snippetConfirmHit(msgX(lParam), msgY(lParam)) {
				switch pressed {
				case "delete":
					d.acceptSnippetConfirm()
				case "cancel":
					d.closeSnippetConfirm()
				}
			}
		}
		return 0
	case wmCaptureChanged:
		if d != nil {
			d.snippetConfirm.pressed = ""
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		if d != nil && (wParam == vkEscape || wParam == vkReturn) {
			// 默认聚焦「取消」：回车/ Esc 均取消，防误删。
			d.closeSnippetConfirm()
			return 0
		}
	case 0x0010: // WM_CLOSE
		if d != nil {
			d.closeSnippetConfirm()
			return 0
		}
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

var getWindow = syscall.NewLazyDLL("user32.dll").NewProc("GetWindow")
var (
	gdiSetTextColor = syscall.NewLazyDLL("gdi32.dll").NewProc("SetTextColor")
	gdiSetBkMode    = syscall.NewLazyDLL("gdi32.dll").NewProc("SetBkMode")
)
