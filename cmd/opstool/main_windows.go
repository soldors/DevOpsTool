package main

import (
	"flag"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/twgh/xcgui/app"
	"github.com/twgh/xcgui/font"
	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/widget"
	"github.com/twgh/xcgui/window"
	"github.com/twgh/xcgui/xc"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"
	"opstool/internal/editor"
	"opstool/internal/winruntime"
)

const (
	windowTitle   = "OpsTool Demo"
	postCount     = 3000
	wmClose       = 0x0010
	windowStyle   = -16 // GWL_STYLE
	windowExStyle = -20 // GWL_EXSTYLE
)

var (
	bg     = xc.RGBA(21, 30, 44, 255)
	line   = xc.RGBA(46, 61, 81, 255)
	fg     = xc.RGBA(226, 234, 245, 255)
	muted  = xc.RGBA(160, 179, 202, 255)
	fill   = xc.RGBA(33, 48, 67, 255)
	accent = xc.RGBA(43, 87, 150, 255)

	user32             = windows.NewLazySystemDLL("user32.dll")
	getDC              = user32.NewProc("GetDC")
	releaseDC          = user32.NewProc("ReleaseDC")
	setProcessDPIAware = user32.NewProc("SetProcessDPIAware")
	getDeviceCaps      = windows.NewLazySystemDLL("gdi32.dll").NewProc("GetDeviceCaps")
)

var samples = [...]string{
	"SELECT\n    id,\n    name,\n    status\nFROM servers\nWHERE status = 'healthy'\nORDER BY name;\n",
	"SELECT\n    status,\n    COUNT(*) AS total\nFROM servers\nGROUP BY status\nORDER BY total DESC;\n",
}

func main() {
	render := flag.String("render", "gdi", "gdi (default), d2d, or auto (same as gdi)")
	smoke := flag.Bool("smoke", false, "verify both editor panes and UI callbacks, then exit")
	flag.Parse()
	if err := run(*render, *smoke); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if !*smoke {
			wapi.MessageBoxW(0, err.Error(), windowTitle, wapi.MB_IconError)
		}
		os.Exit(1)
	}
}

func run(render string, smoke bool) error {
	if render != "auto" && render != "d2d" && render != "gdi" {
		return fmt.Errorf("未知渲染模式 %q，请使用 auto、d2d 或 gdi", render)
	}
	setProcessDPIAware.Call()
	if render != "d2d" {
		return runNative(smoke)
	}
	_, dllPath, err := winruntime.LoadEmbedded("xcgui.dll", xc.DLL)
	if err != nil {
		return err
	}
	if err := xc.SetXcguiPath(dllPath); err != nil {
		return err
	}
	a := app.New(true)
	if a == nil {
		return fmt.Errorf("XCGUI 初始化失败（%s）", render)
	}
	defer a.Exit()
	if render == "d2d" && !a.IsEnableD2D() {
		return fmt.Errorf("当前环境未启用 Direct2D")
	}
	// All layout coordinates are physical pixels scaled from the system DPI.
	a.EnableAutoDPI(false)
	lib, err := editor.Load()
	if err != nil {
		return err
	}
	demo := &demoWindow{dpi: systemDPI(), thread: windows.GetCurrentThreadId(), renderer: "GDI"}
	if a.IsEnableD2D() {
		demo.renderer = "Direct2D"
	}
	if err := demo.create(lib, a.IsEnableD2D()); err != nil {
		return err
	}
	if smoke {
		for index, pane := range demo.panes {
			if !pane.HasSQLHighlight() {
				demo.window.Destroy()
				return fmt.Errorf("标签 %d 的 SQL 关键字未高亮", index+1)
			}
		}
	}
	demo.window.Show()
	demo.selectTab(0)
	if smoke {
		demo.selectTab(1)
		demo.selectTab(0)
		demo.testBridge(func(ok bool) {
			demo.smokePassed = ok
			wapi.PostMessageW(demo.window.GetHWND(), wmClose, 0, 0)
		})
	}
	a.Run()
	if smoke {
		if !demo.smokePassed {
			return fmt.Errorf("界面线程投递测试未完成")
		}
		fmt.Printf("PASS %s: 2 SQL editors highlighted, 3000 UI callbacks completed\n", demo.renderer)
	}
	return nil
}

type demoWindow struct {
	window       *window.Window
	dpi          int32
	thread       uint32
	renderer     string
	tabs         [len(samples)]*widget.Button
	panes        [len(samples)]*editor.Pane
	status       *widget.ShapeText
	separator    *widget.ShapeRect
	uiFont       *font.Font
	active       int
	running      bool
	closePending bool
	closing      atomic.Bool
	smokePassed  bool
}

func (d *demoWindow) create(lib *editor.Library, d2d bool) error {
	p := d.px
	w := window.New(0, 0, p(820), p(510), windowTitle, 0, xcc.Window_Style_Default)
	if w == nil {
		return fmt.Errorf("创建 XCGUI 窗口失败")
	}
	d.window = w
	hwnd := w.GetHWND()
	style := wapi.GetWindowLongPtrW(hwnd, windowStyle)
	wapi.SetWindowLongPtrW(hwnd, windowStyle, style|int(xcc.WS_CLIPCHILDREN))
	if wapi.GetWindowLongPtrW(hwnd, windowStyle)&int(xcc.WS_CLIPCHILDREN) == 0 ||
		wapi.GetWindowLongPtrW(hwnd, windowExStyle)&int(xcc.WS_EX_LAYERED) != 0 {
		w.Destroy()
		return fmt.Errorf("宿主窗口样式不支持原生子窗口")
	}
	w.SetMinimumSize(p(560), p(290))
	w.SetBorderSize(p(1), p(30), p(1), p(1))
	w.ClearBkInfo().EnableDrawBk().AddBkFill(xcc.Window_State_Flag_Leave, bg)
	w.AddBkBorder(xcc.Window_State_Flag_Leave, line, p(1)).SetTitleColor(fg)
	if titleFont := font.NewEX("Microsoft YaHei UI", p(13), xcc.FontStyle_Regular); titleFont != nil {
		w.SetFont(titleFont.Handle)
	}
	d.uiFont = font.NewEX("Microsoft YaHei UI", p(11), xcc.FontStyle_Regular)
	for index, sample := range samples {
		pane, err := lib.NewPane(hwnd, sample, d.dpi, d2d, d.onShortcut)
		if err != nil {
			w.Destroy()
			return err
		}
		d.panes[index] = pane
		d.tabs[index] = d.button(16+86*int32(index), 78, fmt.Sprintf("查询 %d", index+1), func() {
			d.selectTab(index)
		})
	}
	testButton := d.button(202, 106, "测试 F5", func() {
		d.panes[d.active].Focus()
		d.testBridge(nil)
	})
	paintButton(testButton, accent)
	d.button(316, 110, "弹窗测试", func() {
		wapi.MessageBoxW(hwnd, "确认此对话框显示在原生编辑器前方。", "弹窗测试", wapi.MB_IconInformation)
		d.panes[d.active].Focus()
	})
	d.separator = widget.NewShapeRect(p(16), p(80), p(10), p(1), w.Handle)
	d.separator.SetFillColor(line).SetBorderColor(line)
	d.status = widget.NewShapeText(p(18), 0, p(10), p(24), "", w.Handle)
	d.status.SetTextColor(muted).SetTextAlign(xcc.TextAlignFlag_Vcenter | xcc.TextFormatFlag_NoWrap)
	if d.uiFont != nil {
		d.status.SetFont(d.uiFont.Handle)
	}
	w.AddEvent_Size(func(_ int, flags uint, _ *xc.SIZE, _ *bool) int {
		if flags != 1 { // SIZE_MINIMIZED
			d.layout()
		}
		return 0
	})
	w.AddEvent_Close(func(_ int, handled *bool) int {
		if d.running {
			d.closePending = true
			*handled = true
		}
		return 0
	})
	w.AddEvent_Destroy(func(_ int, _ *bool) int {
		d.closing.Store(true)
		return 0
	})
	d.layout()
	return nil
}

func (d *demoWindow) button(x, width int32, label string, action func()) *widget.Button {
	p := d.px
	b := widget.NewButton(p(x), p(43), p(width), p(30), label, d.window.Handle)
	b.SetTextAlign(xcc.TextAlignFlag_Center | xcc.TextAlignFlag_Vcenter)
	b.EnableFocus(false).SetTextColor(fg)
	if d.uiFont != nil {
		b.SetFont(d.uiFont.Handle)
	}
	paintButton(b, fill)
	b.AddEvent_BnClick(func(_ int, _ *bool) int {
		action()
		return 0
	})
	return b
}

func paintButton(b *widget.Button, color uint32) {
	b.ClearBkInfo().AddBkFill(xcc.Button_State_Flag_Leave, color).
		AddBkFill(xcc.Button_State_Flag_Stay, xc.RGBA(55, 78, 109, 255)).
		AddBkFill(xcc.Button_State_Flag_Down, accent)
	b.Redraw()
}

func (d *demoWindow) layout() {
	var rect wapi.RECT
	if !wapi.GetClientRect(d.window.GetHWND(), &rect) {
		return
	}
	p := d.px
	width := max(rect.Right-p(32), 0)
	height := max(rect.Bottom-p(122), 0)
	d.separator.SetSize(width, p(1))
	for _, pane := range d.panes {
		pane.Resize(p(16), p(84), width, height)
	}
	d.status.SetRect(&xc.RECT{Left: p(18), Top: rect.Bottom - p(33), Right: rect.Right - p(16), Bottom: rect.Bottom - p(6)})
}

func (d *demoWindow) selectTab(index int) {
	d.panes[index].Show()
	for i, pane := range d.panes {
		if i != index {
			pane.Hide()
			paintButton(d.tabs[i], fill)
		}
	}
	d.active = index
	paintButton(d.tabs[index], accent)
	d.panes[index].Focus()
	d.setStatus(readyStatus)
}

func (d *demoWindow) onShortcut(shortcut editor.Shortcut) {
	switch shortcut {
	case editor.TestShortcut:
		d.testBridge(nil)
	case editor.NextTab:
		d.selectTab((d.active + 1) % len(d.panes))
	case editor.PreviousTab:
		d.selectTab((d.active + len(d.panes) - 1) % len(d.panes))
	}
}

func (d *demoWindow) testBridge(complete func(bool)) {
	if d.running {
		return
	}
	d.running = true
	d.setStatus(probingStatus)
	started := time.Now()
	go func() {
		var delivered atomic.Int32
		for i := 0; i < postCount && !d.closing.Load(); i++ {
			xc.XC_CallUT(func() {
				if windows.GetCurrentThreadId() == d.thread {
					delivered.Add(1)
				}
			})
		}
		if d.closing.Load() {
			return
		}
		xc.XC_CallUT(func() {
			if d.closing.Load() {
				return
			}
			d.running = false
			count := delivered.Load()
			d.setStatus(bridgeStatus(int(count), time.Since(started)))
			if complete != nil {
				complete(count == postCount)
			} else if d.closePending {
				wapi.PostMessageW(d.window.GetHWND(), wmClose, 0, 0)
			}
		})
	}()
}

func (d *demoWindow) setStatus(text string) {
	d.status.SetText(d.renderer + "  |  " + text).Redraw()
}

const (
	readyStatus   = "就绪  ·  F5 测试投递  ·  Ctrl+Tab 切换查询"
	probingStatus = "正在测试后台投递…"
)

func bridgeStatus(count int, elapsed time.Duration) string {
	return fmt.Sprintf("F5 测试完成  ·  %d/%d 次 UI 投递  ·  %s", count, postCount, elapsed.Round(time.Millisecond))
}

func (d *demoWindow) px(value int32) int32 {
	return (value*d.dpi + 48) / 96
}

func systemDPI() int32 {
	dc, _, _ := getDC.Call(0)
	if dc == 0 {
		return 96
	}
	defer releaseDC.Call(0, dc)
	dpi, _, _ := getDeviceCaps.Call(dc, 88) // LOGPIXELSX
	if dpi == 0 {
		return 96
	}
	return int32(dpi)
}
