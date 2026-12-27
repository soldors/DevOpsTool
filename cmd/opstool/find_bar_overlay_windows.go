package main

// find_bar_overlay_windows.go · 悬浮查找条独立子窗（覆盖在 Scintilla 右上角，
// 打开/关闭不改变编辑器 Top/Height）。
//
// 为什么必须是独立子窗：主窗口样式含 WS_CLIPCHILDREN，主窗 DC 无法在
// Scintilla 子窗之上绘制；把查找条做成带 WS_CLIPSIBLINGS 的兄弟子窗并置于
// 编辑器右上角，才能真正"悬浮覆盖"而不挤压编辑器。

import (
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

var (
	findBarClassOnce sync.Once
	findBarClassOK   bool
	findBarClassName = "OpsToolFindBarV1"
	findBarOwners    sync.Map // hwnd -> *nativeWindow
	findBarHits      sync.Map // hwnd -> *hitRegistry
	findBarHovers    sync.Map // hwnd -> *hoverState（子窗本地客户区坐标）
)

func findBarHoverFor(hwnd uintptr) *hoverState {
	v, _ := findBarHovers.LoadOrStore(hwnd, &hoverState{})
	h, _ := v.(*hoverState)
	if h == nil {
		h = &hoverState{}
		findBarHovers.Store(hwnd, h)
	}
	return h
}

func ensureFindBarClass(instance uintptr) bool {
	findBarClassOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(findBarClassName)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{
			CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
			Style:         0x0002 | 0x0020, // CS_HREDRAW | CS_DBLCLKS
			HbrBackground: 0,
			LpfnWndProc:   syscall.NewCallback(findBarProc),
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			findBarClassOK = true
		}
	})
	return findBarClassOK
}

// syncFindBarWindow 按 d.find.open 与当前布局创建/移动/销毁悬浮查找条子窗。
// 关键：它绝不影响 editor 布局，只读取 l.findBar。
func (d *nativeWindow) syncFindBarWindow(l layout) {
	if d == nil || d.hwnd == 0 || !d.findOverlayOn {
		return
	}
	if !d.find.open {
		d.destroyFindBarWindow()
		return
	}
	bar := l.findBar
	if bar.Right <= bar.Left || bar.Bottom <= bar.Top {
		d.destroyFindBarWindow()
		return
	}
	if d.findBarHwnd == 0 {
		if !ensureFindBarClass(d.instance) {
			return
		}
		hwnd := wapi.CreateWindowEx(0, findBarClassName, "",
			0x40000000|0x10000000|0x04000000, // WS_CHILD|WS_VISIBLE|WS_CLIPSIBLINGS
			bar.Left, bar.Top, bar.Right-bar.Left, bar.Bottom-bar.Top, d.hwnd, 0, d.instance, 0)
		if hwnd == 0 {
			return
		}
		d.findBarHwnd = hwnd
		findBarOwners.Store(hwnd, d)
		findBarHits.Store(hwnd, &hitRegistry{})
		findBarHovers.Store(hwnd, &hoverState{})
	}
	// 位置/尺寸同步 + 置顶到兄弟 Z 序顶部（覆盖 Scintilla）。
	wapi.MoveWindow(d.findBarHwnd, bar.Left, bar.Top, bar.Right-bar.Left, bar.Bottom-bar.Top, true)
	procSetWindowPos.Call(d.findBarHwnd, hwndTop, 0, 0, 0, 0,
		swpNoSize|swpNoMove|swpNoActivate)
	invalidate(d.findBarHwnd)
}

func (d *nativeWindow) destroyFindBarWindow() {
	if d == nil || d.findBarHwnd == 0 {
		return
	}
	hwnd := d.findBarHwnd
	d.findBarHwnd = 0
	findBarOwners.Delete(hwnd)
	findBarHits.Delete(hwnd)
	findBarHovers.Delete(hwnd)
	procDestroyWindow.Call(hwnd)
}

// paintFindBarOverlay 在查找条子窗 DC 上绘制（本地坐标 0,0,w,h）。
func (d *nativeWindow) paintFindBarOverlay(dc uintptr, w, h int32) {
	reg, _ := findBarHits.Load(d.findBarHwnd)
	hit, _ := reg.(*hitRegistry)
	if hit == nil {
		hit = &hitRegistry{}
		findBarHits.Store(d.findBarHwnd, hit)
	}
	hit.reset()
	// 复用既有绘制例程：命中暂存到本地 registry，并临时安装子窗本地 hover 状态
	//（绝不能使用主窗坐标 d.windowHover，否则按钮悬停偏移）。
	hover := findBarHoverFor(d.findBarHwnd)
	// The overlay has its own hit list. Preserve the main window input
	// target before temporarily replacing that list.
	savedFocus := d.paintFocusAction
	d.paintFocusAction = d.inputTarget().field
	defer func() { d.paintFocusAction = savedFocus }()
	savedHits := d.hits
	savedHover := d.paintHover
	d.hits = *hit
	d.paintHover = hover
	d.paintFindBar(dc, box(0, 0, w, h))
	d.paintHover = savedHover
	*hit = d.hits
	d.hits = savedHits

	// 把本次绘制的可命中矩形写入 hover.regions，供下次 WM_MOUSEMOVE 精确计算脏区重绘。
	hover.regions = hover.regions[:0]
	for _, r := range hit.regions {
		hover.regions = append(hover.regions, r.rect)
	}
}

func findBarProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := findBarOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	lookup := func(x, y int32) (hitRegion, bool) {
		if v, ok := findBarHits.Load(hwnd); ok {
			if reg, _ := v.(*hitRegistry); reg != nil {
				return reg.at(x, y)
			}
		}
		return hitRegion{}, false
	}
	switch msg {
	case wmImeStartComposition, wmImeComposition, wmImeChar, wmImeEndComposition, wmImeSetContext:
		if d != nil && d.find.open && d.handleIMEWindow(hwnd, msg, wParam, lParam) {
			return 0
		}
	case 0x0008:
		if d != nil && d.ime.source == hwnd {
			d.cancelInputComposition()
		}

	case 0x000F: // WM_PAINT
		if d == nil {
			return 0
		}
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
			var rc wapi.RECT
			wapi.GetClientRect(hwnd, &rc)
			var buf paintBuffer
			if buf.prepare(dc, rc.Right, rc.Bottom) {
				d.paintFindBarOverlay(buf.dc, rc.Right, rc.Bottom)
				buf.present(dc, box(0, 0, rc.Right, rc.Bottom))
				buf.release()
			} else {
				d.paintFindBarOverlay(dc, rc.Right, rc.Bottom)
			}
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x0202: // WM_LBUTTONUP
		if d == nil {
			return 0
		}
		x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
		if reg, ok := lookup(x, y); ok {
			d.dispatchFindBarAction(reg.action)
		}
		return 0
	case 0x0200: // WM_MOUSEMOVE
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			findBarHoverFor(hwnd).move(hwnd, x, y)
		}
		return 0
	case wmMouseLeave:
		if d != nil {
			findBarHoverFor(hwnd).leave(hwnd)
			invalidate(hwnd)
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		if d != nil && d.find.open {
			d.imeKeyBoundary()
			if d.ime.active {
				if wParam == vkEscape {
					d.cancelInputComposition()
					return 0
				}
				break
			}
			switch wParam {
			case 0x1B: // Esc
				d.sqlFindClose()
				return 0
			case 0x0D: // Enter -> 下一个；Shift+Enter -> 上一个
				if shiftDown() {
					d.sqlFindPrev()
				} else {
					d.sqlFindNext()
				}
				d.focusSQLFindInputNow()
				return 0
			case 0x72: // F3 / Shift+F3
				if shiftDown() {
					d.sqlFindPrev()
				} else {
					d.sqlFindNext()
				}
				d.focusSQLFindInputNow()
				return 0
			}
			if ctrlDown() {
				switch wParam {
				case 'A':
					// 全选当前查询：下一次输入替换整段查询（复用 prefilled 语义）。
					d.find.prefilled = true
					invalidate(hwnd)
					d.invalidate()
					return 0
				case 'V':
					d.readClipboardForInput(func(text string) bool {
						if i := strings.IndexAny(text, "\r\n"); i >= 0 {
							text = text[:i]
						}
						if text != "" {
							d.sqlFindAppend(text)
						}
						return true
					})
					return 0
				}
			}
		}
		return 0
	case 0x0102: // WM_CHAR（此前误写为 0x0300 WM_CUT 导致按键无反应）
		if d != nil && d.find.open {
			if wParam >= 0x20 || wParam == vkBack {
				d.onChar(wParam)
			}
		}
		return 0
	case 0x0002: // WM_DESTROY
		findBarHovers.Delete(hwnd)
		releasePopupBuffer(hwnd)
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// focusSQLFindInputNow 把键盘焦点目标锁定到查找输入框（不跳转匹配项）。
func (d *nativeWindow) focusSQLFindInputNow() {
	d.focusAfterPaint = act("sql-find-input", "", 0)
	d.keyboardFocus = true
	d.textTargetKind = ""
	// 主窗命中表已登记 sql-find-input 时立即同步 focusIndex，使 inputTarget() 即刻生效。
	for i := 0; i < d.hits.focusCount(); i++ {
		if row, ok := d.hits.focusRect(i); ok && row.action.kind == "sql-find-input" {
			d.focusIndex = i
			break
		}
	}
	if d.hwnd != 0 {
		wapi.SetFocus(d.hwnd)
	}
	d.invalidate()
	if d.findBarHwnd != 0 {
		invalidate(d.findBarHwnd)
	}
}

// isSQLFindInputFocused 判断查找输入区当前是否处于激活输入态（用于自绘聚焦框与光标）。
func (d *nativeWindow) isSQLFindInputFocused() bool {
	if d == nil || !d.find.open {
		return false
	}
	targetOK := d.paintFocusAction.kind == "sql-find-input" || d.focusAfterPaint.kind == "sql-find-input" || d.inputTarget().field.kind == "sql-find-input"
	if !targetOK {
		return false
	}
	if d.hwnd == 0 {
		return true
	}
	focus, _, _ := settingsGetFocus.Call()
	if focus == 0 {
		return true
	}
	return focus == d.hwnd || (d.findBarHwnd != 0 && focus == d.findBarHwnd)
}

// dispatchFindBarAction 把查找条子窗的点击路由到既有查找动作。
func (d *nativeWindow) dispatchFindBarAction(a action) {
	switch a.kind {
	case "sql-find-input":
		// 单击输入区只重聚输入焦点，绝不误跳下一项（下一项仅由 Enter 或 ↓ 触发）。
		d.focusSQLFindInputNow()
	case "sql-find-case":
		d.sqlFindToggleCase()
		d.focusSQLFindInputNow()
	case "sql-find-prev":
		d.sqlFindPrev()
		d.focusSQLFindInputNow()
	case "sql-find-next":
		d.sqlFindNext()
		d.focusSQLFindInputNow()
	case "sql-find-close":
		d.sqlFindClose()
	}
}

func (d *nativeWindow) findBarFocused() bool {
	if d.findBarHwnd == 0 {
		return false
	}
	h, _, _ := settingsGetFocus.Call()
	return h == d.findBarHwnd
}
