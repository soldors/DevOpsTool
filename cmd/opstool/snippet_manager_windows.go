package main

// snippet_manager_windows.go · 「SQL 快捷输入」独立管理弹窗（检查点 1：框架）。
//
// 生命周期照抄 snippet_dialog_windows.go：注册窗口类 → 圆角 region → 离屏预绘 →
// 禁用主窗 → 显示；关闭时先恢复主窗再销毁并释放离屏缓冲。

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
	open              bool
	hwnd              uintptr
	width             int32
	height            int32
	hover             string
	filter            string
	scroll            int32
	filterHwnd        uintptr
	filterPlaceholder bool
	filterHover       bool
	scrollBar         SlimScrollBarCore
	scrollPressed     bool
	pressed           string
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
		if atom, _, _ := registerMenuClass.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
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

// openSnippetManagerWith 打开管理弹窗并恢复筛选词与滚动位置。
func (d *nativeWindow) openSnippetManagerWith(filter string, scroll int32) {
	d.openSnippetManager()
	if !d.snippetMgr.open {
		return
	}
	d.snippetMgr.filter = filter
	d.snippetMgr.scroll = scroll
	if d.snippetMgr.filterHwnd != 0 && filter != "" {
		wapi.SendMessageW(d.snippetMgr.filterHwnd, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(filter))))
	}
	l := d.snippetManagerLayout()
	items := d.snippetManagerVisibleItems()
	d.snippetMgr.scroll = snippetManagerScrollClamp(scroll,
		int32(len(items))*d.px(snippetMgrRowHeight), l.list.Bottom-l.list.Top)
	invalidatePopup(d.snippetMgr.hwnd, nil)
}

// openSnippetManager 打开独立管理弹窗（不切换左侧对象树页签）。
func (d *nativeWindow) openSnippetManager() {
	if d == nil || d.hwnd == 0 {
		return
	}
	if d.snippetMgr.open {
		wapi.SetForegroundWindow(d.snippetMgr.hwnd)
		return
	}
	if !ensureSnippetManagerClass(d.instance) {
		return
	}
	d.closeContextMenu()
	d.clearToast()
	w, h := d.px(snippetMgrWidth), d.px(snippetMgrHeight)
	hwnd := wapi.CreateWindowEx(0x00000008, "OpsToolSnippetManager", "SQL 快捷输入",
		xcc.WS_POPUP|xcc.WS_CLIPCHILDREN, 0, 0, w, h, d.hwnd, 0, d.instance, 0)
	if hwnd == 0 {
		return
	}
	d.snippetMgr = snippetManagerState{open: true, hwnd: hwnd, width: w, height: h, hover: "", filter: ""}
	snippetManagerOwners.Store(hwnd, d)
	// 居中到主窗所在显示器工作区（复用既有 monitorFromWindow，不新增指针调用）。
	rect := d.snippetManagerCenter(hwnd, w, h)
	wapi.MoveWindow(hwnd, rect.Left, rect.Top, w, h, false)
	d.snippetManagerCreateFilter(hwnd)
	applyPopupRegion(hwnd, w, h, d.px(10))
	enableWindow.Call(d.hwnd, 0)
	// 首帧离屏预绘，避免闪白。
	popupRenderOffscreen(hwnd, w, h, func(dc uintptr) { d.paintSnippetManager(dc) })
	showWindowNative.Call(hwnd, 4) // SW_SHOWNOACTIVATE
	wapi.SetForegroundWindow(hwnd)
	d.invalidate()
}

// snippetManagerCenter 在主窗显示器工作区内居中。
func (d *nativeWindow) snippetManagerCenter(hwnd uintptr, w, h int32) wapi.RECT {
	var work wapi.RECT
	var src wapi.RECT
	getWindowRect.Call(d.hwnd, uintptr(unsafe.Pointer(&src)))
	mon, _, _ := monitorFromWindow.Call(d.hwnd, 2) // MONITOR_DEFAULTTONEAREST
	mi := monitorInfoW{CbSize: uint32(unsafe.Sizeof(monitorInfoW{}))}
	if mon != 0 {
		getMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
		work = mi.RcWork
	}
	if work.Right <= work.Left || work.Bottom <= work.Top {
		work = wapi.RECT{Right: 1280, Bottom: 800}
	}
	left := work.Left + (work.Right-work.Left-w)/2
	top := work.Top + (work.Bottom-work.Top-h)/2
	return wapi.RECT{Left: left, Top: top, Right: left + w, Bottom: top + h}
}

// snippetManagerCount 返回当前片段条数。
func (d *nativeWindow) snippetManagerCount() int {
	if d == nil || d.favoritesStore == nil {
		return 0
	}
	n := 0
	for _, it := range d.favoritesStore.Items() {
		if it.Kind == sqlstore.FavoriteKindSnippet {
			n++
		}
	}
	return n
}

// paintSnippetManager 绘制弹窗框架（检查点 1：无列表交互）。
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
		condColor(d.snippetMgr.hover == "close", pal.divider, pal.nav))
	p.textCenter(dc, l.closeR, p.body, pal.text3, "✕")
	// 引导条
	p.fillRect(dc, l.hint, pal.nav)
	p.textLeft(dc, box(l.hint.Left, l.hint.Top, l.hint.Right-l.hint.Left, px(18)),
		p.status, pal.text3, "在编辑器中输入短语后按 [Tab] 展开为对应语句（大小写不敏感；未命中时 Tab 仍为缩进）。")
	p.textLeft(dc, box(l.hint.Left, l.hint.Top+px(20), l.hint.Right-l.hint.Left, px(18)),
		p.status, pal.text3, "支持 $CURSOR 定位光标、$DATE 插入当天日期，短语保存在本机。")
	// 操作栏（占位：筛选框外壳 + 新增按钮）
	aaFillRoundRect(dc, p, l.filterShell, px(6), pal.surface)
	aaStrokeRoundRect(dc, p, l.filterShell, px(6), pal.border, 1)
	// 占位提示由原生 EDIT 的 EM_SETCUEBANNER 负责（避免被 EDIT 遮挡只剩半个字）。
	aaFillRoundRect(dc, p, l.addBtn, px(6), pal.accent)
	p.textCenter(dc, l.addBtn, p.status, pal.onFill, "＋ 新增")
	// 列表
	aaStrokeRoundRect(dc, p, l.list, px(8), pal.border, 1)
	d.paintSnippetManagerList(dc, l, pal)
	// Footer
	drawCrispHLine(p, dc, 0, l.footer.Top, w, pal.border)
	p.textLeft(dc, l.footerNote, p.status, pal.text3, "片段保存在本机，最多 500 条")
	aaStrokeRoundRect(dc, p, l.closeBtn, px(6), pal.border, 1)
	p.textCenter(dc, l.closeBtn, p.status, pal.text3, "关闭")
}

// condColor 三目颜色选择。
func condColor(cond bool, yes, no uint32) uint32 {
	if cond {
		return yes
	}
	return no
}

// snippetManagerHit 依据坐标返回命中标识。
func (d *nativeWindow) snippetManagerHit(x, y int32) string {
	l := d.snippetManagerLayout()
	switch {
	case insideRect(l.closeR, x, y):
		return "close"
	case insideRect(l.addBtn, x, y):
		return "add"
	case insideRect(l.closeBtn, x, y):
		return "footer-close"
	case insideRect(l.filterShell, x, y):
		return "filter"
	}
	return ""
}

// closeSnippetManager 关闭并恢复主窗（任何路径都幂等）。
func (d *nativeWindow) closeSnippetManager() {
	if d == nil || !d.snippetMgr.open {
		return
	}
	d.closeSnippetConfirm()
	hwnd := d.snippetMgr.hwnd
	d.snippetManagerDestroyFilter()
	d.snippetMgr = snippetManagerState{}
	d.restoreMainWindowBeforeDestroy()
	if hwnd != 0 {
		snippetManagerOwners.Delete(hwnd)
		destroyWindowW.Call(hwnd)
		releasePopupBuffer(hwnd)
	}
	if d.hwnd != 0 {
		enableWindow.Call(d.hwnd, 1)
		wapi.SetForegroundWindow(d.hwnd)
		d.invalidate()
	}
}

func snippetManagerProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := snippetManagerOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0133: // WM_CTLCOLOREDIT：占位文本用弱化灰色
		if d != nil && d.snippetMgr.filterPlaceholder && uintptr(lParam) == d.snippetMgr.filterHwnd {
			gdiSetTextColor.Call(wParam, uintptr(colorRef(rgb(0x8A, 0x8F, 0x98))))
			gdiSetBkMode.Call(wParam, 1) // TRANSPARENT
		}
		ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F: // WM_PAINT
		var ps paintStruct
		dc, _, _ := beginPaintW.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if d != nil && dc != 0 {
			w, h := d.snippetMgr.width, d.snippetMgr.height
			p := func(mem uintptr) { d.paintSnippetManager(mem) }
			popupPaintBuffered(hwnd, dc, w, h, p)
		}
		endPaintW.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0020: // WM_SETCURSOR
		if d != nil {
			x, y := d.windowHover.x, d.windowHover.y
			if cur := snippetManagerCursor(d.snippetManagerHit(x, y)); cur != 0 {
				snippetSetCursor.Call(cur)
				return 1
			}
		}
		ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	case 0x0200: // WM_MOUSEMOVE
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			if d.snippetMgr.scrollPressed {
				if _, pos := d.snippetMgr.scrollBar.OnMouseMove(int(x), int(y)); true {
					l := d.snippetManagerLayout()
					d.snippetMgr.scroll = snippetManagerScrollClamp(int32(pos),
						int32(len(d.snippetManagerVisibleItems()))*d.px(snippetMgrRowHeight), l.list.Bottom-l.list.Top)
					invalidatePopup(hwnd, nil)
				}
				return 0
			}
			d.windowHover.x, d.windowHover.y = x, y
			d.windowHover.active = true
			hover := d.snippetManagerHit(x, y)
			if hover != d.snippetMgr.hover {
				d.snippetMgr.hover = hover
				invalidatePopup(hwnd, nil)
			}
			trackPopupLeave(hwnd)
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if d != nil && d.snippetMgr.scrollPressed {
			d.snippetMgr.scrollPressed = false
			d.snippetMgr.scrollBar.OnMouseUp()
			releaseCapture.Call()
			return 0
		}
	case 0x0201: // WM_LBUTTONDOWN
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			if d.snippetManagerClick(hwnd, x, y) {
				return 0
			}
			return 0
		}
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

var (
	snippetLoadCursor = syscall.NewLazyDLL("user32.dll").NewProc("LoadCursorW")
	snippetSetCursor  = syscall.NewLazyDLL("user32.dll").NewProc("SetCursor")
)

// snippetManagerCursor 返回命中项对应的光标（按钮手型，其余箭头）。
func snippetManagerCursor(hit string) uintptr {
	cur, _, _ := snippetLoadCursor.Call(0, 32512) // IDC_ARROW
	switch hit {
	case "close", "add", "footer-close":
		cur, _, _ = snippetLoadCursor.Call(0, 32649) // IDC_HAND
	case "filter":
		cur, _, _ = snippetLoadCursor.Call(0, 32513) // IDC_IBEAM
	}
	return cur
}
