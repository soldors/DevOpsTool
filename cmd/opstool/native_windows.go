package main

import (
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"
	"opstool/internal/editor"
)

const (
	nativeClass     = "OpsToolNativeWindow"
	nativeRenderer  = "GDI 自绘"
	nativeTabFirst  = 100
	nativeTest      = nativeTabFirst + len(samples)
	nativePopup     = nativeTest + 1
	nativeMinimize  = nativePopup + 1
	nativeMaximize  = nativeMinimize + 1
	nativeClose     = nativeMaximize + 1
	nativeStatus    = nativeClose + 1
	nativeDialogOK  = nativeStatus + 1
	nativeFileFirst = nativeDialogOK + 1
	wmCommand       = 0x0111
	wmProbe         = 0x8001 // WM_APP + 1
	wmProbeDone     = 0x8002 // WM_APP + 2
	bsOwnerDraw     = 0x000b
	ssOwnerDraw     = 0x000d
	titleHeight     = 48
)

var scriptNames = [...]string{"健康检查.sql", "状态汇总.sql"}

var nativeButtonLabels = [...]string{scriptNames[0], scriptNames[1], "界面自检 F5", "工作台说明", "最小化", "最大化", "关闭"}

var (
	nativeUI   *nativeWindow // A process has one UI thread and one demo window.
	loadCursor = user32.NewProc("LoadCursorW")
)

type nativeWindow struct {
	hwnd         uintptr
	dpi          int32
	thread       uint32
	buttons      [len(nativeButtonLabels)]uintptr
	files        [len(samples)]uintptr
	status       uintptr
	statusText   string
	popup        uintptr
	instance     uintptr
	painter      nativePainter
	workspace    workbenchLayout
	panes        [len(samples)]*editor.Pane
	active       int
	started      time.Time
	probe        probeResult
	ready        bool
	closePending bool
	smoke        bool
	smokePassed  bool
	maximized    bool
}

func runNative(smoke bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := editor.Load()
	if err != nil {
		return err
	}
	d := &nativeWindow{dpi: systemDPI(), thread: windows.GetCurrentThreadId(), smoke: smoke}
	d.painter = newNativePainter(d.dpi)
	defer d.painter.release()
	nativeUI = d
	defer func() { nativeUI = nil }()
	if err := d.create(lib); err != nil {
		if d.hwnd != 0 {
			wapi.DestroyWindow(d.hwnd)
		}
		return err
	}
	wapi.ShowWindow(d.hwnd, xcc.SW_SHOW)
	d.selectTab(0)
	wapi.UpdateWindow(d.hwnd)
	if smoke {
		if err := d.verifyControls(); err != nil {
			wapi.DestroyWindow(d.hwnd)
			return err
		}
		d.selectTab(1)
		d.selectTab(0)
		d.startProbe()
	}

	// Reserve the trailing DWORD of Win32 MSG on both 32 and 64 bits.
	var packet struct {
		msg     wapi.MSG
		padding uint32
	}
	for {
		switch wapi.GetMessage(&packet.msg, 0, 0, 0) {
		case -1:
			return fmt.Errorf("读取 Win32 窗口消息失败")
		case 0:
			if smoke {
				if !d.smokePassed {
					return fmt.Errorf("界面线程投递测试未完成")
				}
				fmt.Println("PASS Win32 GDI: chrome visible, 2 SQL editors highlighted, 3000 UI callbacks completed")
			}
			return nil
		default:
			if d.popup != 0 && packet.msg.Message == wapi.WM_KEYDOWN && (packet.msg.WParam == 13 || packet.msg.WParam == 27) {
				d.closePopup()
				continue
			}
			wapi.TranslateMessage(&packet.msg)
			wapi.DispatchMessage(&packet.msg)
		}
	}
}

func (d *nativeWindow) create(lib *editor.Library) error {
	d.instance = wapi.GetModuleHandleW("")
	className, _ := windows.UTF16PtrFromString(nativeClass)
	cursor, _, _ := loadCursor.Call(0, wapi.IDC_ARROW)
	class := wapi.WNDCLASSEX{
		CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
		LpfnWndProc:   syscall.NewCallback(nativeWindowProc),
		HInstance:     d.instance,
		HCursor:       cursor,
		LpszClassName: uintptr(unsafe.Pointer(className)),
	}
	classAtom := wapi.RegisterClassEx(&class)
	runtime.KeepAlive(className)
	if classAtom == 0 {
		return fmt.Errorf("注册 Win32 主窗口失败")
	}
	p := d.px
	area := monitorInfo(0).RcWork
	width := min(p(1120), max(1, area.Right-area.Left-p(24)))
	height := min(p(680), max(1, area.Bottom-area.Top-p(24)))
	style := xcc.WS_POPUP | xcc.WS_THICKFRAME | xcc.WS_SYSMENU | xcc.WS_MINIMIZEBOX | xcc.WS_MAXIMIZEBOX | xcc.WS_CLIPCHILDREN
	d.hwnd = wapi.CreateWindowEx(xcc.WS_EX_APPWINDOW, nativeClass, windowTitle, style,
		area.Left+(area.Right-area.Left-width)/2, area.Top+(area.Bottom-area.Top-height)/2, width, height, 0, 0, d.instance, 0)
	if d.hwnd == 0 {
		return fmt.Errorf("创建 Win32 主窗口失败")
	}
	applyDWMDecoration(d.hwnd)
	for index, label := range nativeButtonLabels {
		hwnd := d.button(d.hwnd, nativeTabFirst+index, label)
		if hwnd == 0 {
			return fmt.Errorf("创建按钮 %s 失败", label)
		}
		d.buttons[index] = hwnd
	}
	for index, label := range scriptNames {
		d.files[index] = d.button(d.hwnd, nativeFileFirst+index, label)
		if d.files[index] == 0 {
			return fmt.Errorf("创建工作区脚本 %s 失败", label)
		}
	}
	d.status = wapi.CreateWindowEx(0, "STATIC", "", xcc.WS_CHILD|xcc.WS_VISIBLE|ssOwnerDraw,
		0, 0, 0, 0, d.hwnd, uintptr(nativeStatus), d.instance, 0)
	if d.status == 0 {
		return fmt.Errorf("创建状态栏失败")
	}
	for index, sample := range samples {
		pane, err := lib.NewPane(d.hwnd, sample, d.dpi, false, d.shortcut)
		if err != nil {
			return err
		}
		d.panes[index] = pane
	}
	d.ready = true
	d.layout()
	return nil
}

func (d *nativeWindow) button(parent uintptr, id int, text string) uintptr {
	return wapi.CreateWindowEx(0, "BUTTON", text, xcc.WS_CHILD|xcc.WS_VISIBLE|xcc.WS_TABSTOP|bsOwnerDraw,
		0, 0, 0, 0, parent, uintptr(id), d.instance, 0)
}

func (d *nativeWindow) layout() {
	var rect wapi.RECT
	if !wapi.GetClientRect(d.hwnd, &rect) {
		return
	}
	p := d.px
	d.workspace = d.workbenchLayout(rect)
	w := d.workspace
	for index := range scriptNames {
		moveControl(d.buttons[index], box(w.tabs.Left+p(12)+int32(index)*p(156), w.tabs.Top+p(5), p(152), p(34)))
		if w.sidebar.Right > 0 {
			moveControl(d.files[index], box(p(12), p(208)+int32(index)*p(39), w.sidebar.Right-p(24), p(33)))
			wapi.ShowWindow(d.files[index], xcc.SW_SHOWNA)
		} else {
			wapi.ShowWindow(d.files[index], xcc.SW_HIDE)
		}
	}
	moveControl(d.buttons[nativeTest-nativeTabFirst], box(rect.Right-p(148), w.toolbar.Top+p(8), p(128), p(32)))
	moveControl(d.buttons[nativePopup-nativeTabFirst], box(rect.Right-p(239), w.toolbar.Top+p(8), p(82), p(32)))
	captionWidth, inset := p(44), p(6)
	for index, button := range d.buttons[nativeMinimize-nativeTabFirst:] {
		wapi.MoveWindow(button, rect.Right-inset-int32(3-index)*captionWidth, inset, captionWidth, p(30), true)
	}
	for _, pane := range d.panes {
		pane.Resize(w.editor.Left, w.editor.Top, w.editor.Right-w.editor.Left, w.editor.Bottom-w.editor.Top)
	}
	moveControl(d.status, w.footer)
	invalidate(d.hwnd)
}

func (d *nativeWindow) selectTab(index int) {
	d.panes[index].Show()
	d.active = index
	for i, pane := range d.panes {
		if i != index {
			pane.Hide()
		}
		invalidate(d.buttons[i])
		invalidate(d.files[i])
	}
	d.panes[index].Focus()
	if d.started.IsZero() {
		d.setStatus("就绪  ·  Ctrl+Tab 切换脚本")
	}
}

func (d *nativeWindow) shortcut(shortcut editor.Shortcut) {
	switch shortcut {
	case editor.TestShortcut:
		d.startProbe()
	case editor.NextTab, editor.PreviousTab:
		d.selectTab(1 - d.active)
	}
}

func (d *nativeWindow) verifyControls() error {
	for _, control := range append(d.buttons[:], d.status) {
		var rect wapi.RECT
		if !wapi.IsWindowVisible(control) || !wapi.GetClientRect(control, &rect) || rect.Right <= 0 || rect.Bottom <= 0 {
			return fmt.Errorf("Win32 工具栏或状态栏不可见")
		}
	}
	for index, pane := range d.panes {
		if !pane.HasSQLHighlight() {
			return fmt.Errorf("标签 %d 的 SQL 关键字未高亮", index+1)
		}
	}
	return nil
}

func (d *nativeWindow) startProbe() {
	if !d.started.IsZero() {
		return
	}
	d.started = time.Now()
	d.probe = probeResult{}
	d.setStatus(probingStatus)
	hwnd := d.hwnd
	go func() {
		var delivered int
		// A synchronous message bounds the number of outstanding UI requests.
		for i := 0; i < postCount; i++ {
			if wapi.SendMessageW(hwnd, wmProbe, 0, 0) != 1 {
				break
			}
			delivered++
		}
		wapi.SendMessageW(hwnd, wmProbeDone, uintptr(delivered), 0)
	}()
}

func (d *nativeWindow) setStatus(text string) {
	d.statusText = nativeRenderer + "    |    " + text
	wapi.SetWindowText(d.status, d.statusText)
	invalidate(d.status)
	invalidate(d.buttons[nativeTest-nativeTabFirst])
	if area := d.workspace.diagnostics; area.Bottom > area.Top {
		invalidateRect.Call(d.hwnd, uintptr(unsafe.Pointer(&area)), 0)
	}
}

func (d *nativeWindow) px(value int32) int32 {
	return (value*d.dpi + 48) / 96
}

func nativeWindowProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	d := nativeUI
	if message == wmNCCalcSize || message == wmNCPaint {
		return 0
	}
	if message == wmNCActivate {
		return 1
	}
	if d != nil && d.popup == hwnd {
		return d.popupProc(hwnd, message, wParam, lParam)
	}
	if d != nil && message == wmGetMinMaxInfo && (d.hwnd == 0 || d.hwnd == hwnd) {
		d.setWindowLimits(hwnd, lParam)
		return 0
	}
	if d == nil || d.hwnd != hwnd || !d.ready {
		return wapi.DefWindowProc(hwnd, message, wParam, lParam)
	}
	switch message {
	case wapi.WM_PAINT:
		d.paintWindow(hwnd, false)
		return 0
	case wmEraseBackground:
		return 1
	case wmDrawItem:
		d.drawControl(messagePointer[drawItem](lParam))
		return 1
	case wmNCHitTest:
		return d.hitTest(hwnd, lParam)
	case wapi.WM_SIZE:
		if wParam != wapi.SIZE_MINIMIZED {
			d.maximized = wParam == wapi.SIZE_MAXIMIZED
			label := "最大化"
			if d.maximized {
				label = "还原"
			}
			wapi.SetWindowText(d.buttons[nativeMaximize-nativeTabFirst], label)
			d.layout()
		}
	case wmCommand:
		if lParam == 0 || wParam>>16 != 0 { // Handle button clicks only.
			break
		}
		switch id := int(wParam & 0xffff); id {
		case nativeTabFirst, nativeTabFirst + 1:
			d.selectTab(id - nativeTabFirst)
		case nativeFileFirst, nativeFileFirst + 1:
			d.selectTab(id - nativeFileFirst)
		case nativeTest:
			d.panes[d.active].Focus()
			d.startProbe()
		case nativePopup:
			d.showPopup()
		case nativeMinimize:
			wapi.ShowWindow(hwnd, xcc.SW_MINIMIZE)
		case nativeMaximize:
			mode := xcc.SW_SHOWMAXIMIZED
			if d.maximized {
				mode = xcc.SW_RESTORE
			}
			wapi.ShowWindow(hwnd, mode)
			d.panes[d.active].Focus()
		case nativeClose:
			wapi.PostMessageW(hwnd, wmClose, 0, 0)
		}
		return 0
	case wmProbe:
		if windows.GetCurrentThreadId() == d.thread {
			return 1
		}
		return 0
	case wmProbeDone:
		d.probe = probeResult{delivered: int(wParam), elapsed: time.Since(d.started), complete: true}
		d.started = time.Time{}
		d.setStatus(bridgeStatus(d.probe.delivered, d.probe.elapsed))
		d.smokePassed = wParam == postCount
		if d.smoke || d.closePending {
			wapi.PostMessageW(hwnd, wmClose, 0, 0)
		}
		return 0
	case wmClose:
		if !d.started.IsZero() {
			d.closePending = true
			return 0
		}
	case wapi.WM_DESTROY:
		wapi.PostQuitMessage(0)
		return 0
	}
	return wapi.DefWindowProc(hwnd, message, wParam, lParam)
}
