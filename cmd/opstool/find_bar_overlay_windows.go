package main

// find_bar_overlay_windows.go · 悬浮查找条独立子窗（覆盖在 Scintilla 右上角，
// 打开/关闭不改变编辑器 Top/Height）。
//
// 为什么必须是独立子窗：主窗口样式含 WS_CLIPCHILDREN，主窗 DC 无法在
// Scintilla 子窗之上绘制；把查找条做成带 WS_CLIPSIBLINGS 的兄弟子窗并置于
// 编辑器右上角，才能真正"悬浮覆盖"而不挤压编辑器。

import (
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
)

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
		if atom, _, _ := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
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
	}
	// 位置/尺寸同步 + 置顶到兄弟 Z 序顶部（覆盖 Scintilla）。
	wapi.MoveWindow(d.findBarHwnd, bar.Left, bar.Top, bar.Right-bar.Left, bar.Bottom-bar.Top, true)
	modalSetWindowPos.Call(d.findBarHwnd, hwndTop, 0, 0, 0, 0,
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
	destroyWindowW.Call(hwnd)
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
	// 复用既有绘制例程：命中暫存到本地 registry，并临时安装 hover 状态
	// （paintFindBar 会调用 hoverIn，子窗 WM_PAINT 时 d.paintHover 可能为 nil）。
	savedHits := d.hits
	savedHover := d.paintHover
	d.hits = *hit
	d.paintHover = &d.windowHover
	d.paintFindBar(dc, box(0, 0, w, h))
	d.paintHover = savedHover
	*hit = d.hits
	d.hits = savedHits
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
		dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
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
		endPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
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
			changed := false
			if reg, ok := findBarHits.Load(hwnd); ok {
				if r, _ := reg.(*hitRegistry); r != nil {
					for i := range r.regions {
						if inside(r.regions[i].rect, x, y) {
							changed = true
							break
						}
					}
				}
			}
			_ = changed
			invalidate(hwnd)
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		if d != nil {
			switch wParam {
			case 0x1B: // Esc
				d.sqlFindClose()
				return 0
			case 0x0D: // Enter -> 下一个
				d.sqlFindNext()
				return 0
			}
		}
		return 0
	case 0x0300: // WM_CHAR
		if d != nil && wParam >= 0x20 {
			d.sqlFindAppend(string(rune(wParam)))
			return 0
		}
		if d != nil && wParam == 0x08 {
			d.sqlFindBackspace()
			return 0
		}
		return 0
	case 0x0002: // WM_DESTROY
		releasePopupBuffer(hwnd)
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// dispatchFindBarAction 把查找条子窗的点击路由到既有查找动作。
func (d *nativeWindow) dispatchFindBarAction(a action) {
	switch a.kind {
	case "sql-find-input":
		d.sqlFindMove(true)
	case "sql-find-case":
		d.sqlFindToggleCase()
	case "sql-find-prev":
		d.sqlFindPrev()
	case "sql-find-next":
		d.sqlFindNext()
	case "sql-find-close":
		d.sqlFindClose()
	}
}
