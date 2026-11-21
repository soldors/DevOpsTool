package editor

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xc"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"

	"opstool/internal/winruntime"
)

const (
	sciSetText          = 2181
	sciSetCodePage      = 2037
	sciSetILexer        = 4033
	sciSetKeywords      = 4005
	sciSetTechnology    = 2630
	sciSetMarginWidth   = 2242
	sciSetMarginType    = 2240
	sciStyleClearAll    = 2050
	sciStyleSetFore     = 2051
	sciStyleSetBack     = 2052
	sciStyleSetSize     = 2055
	sciStyleSetFont     = 2056
	sciSetSelBack       = 2068
	sciSetCaretFore     = 2069
	sciSetTabWidth      = 2036
	sciSetMarginLeft    = 2155
	sciSetMarginRight   = 2157
	sciSetScrollWidth   = 2274
	sciTrackScrollWidth = 2516
	sciSetCaretLineBack = 2098
	sciShowCaretLine    = 2096
	sciEmptyUndoBuffer  = 2175
	sciGetStyleAt       = 2010
	sciColourise        = 4003
	styleDefault        = 32
	styleLineNumber     = 33

	wmKeyDown   = 0x0100
	wmChar      = 0x0102
	wmNCDestroy = 0x0082
	vkShift     = 0x10
	vkControl   = 0x11
	vkTab       = 0x09
	vkF5        = 0x74
)

type Shortcut uint8

const (
	TestShortcut Shortcut = iota + 1
	NextTab
	PreviousTab
)

var (
	commonControls    = windows.NewLazySystemDLL("comctl32.dll")
	setWindowSubclass = commonControls.NewProc("SetWindowSubclass")
	removeSubclass    = commonControls.NewProc("RemoveWindowSubclass")
	defSubclass       = commonControls.NewProc("DefSubclassProc")
	getKeyState       = windows.NewLazySystemDLL("user32.dll").NewProc("GetKeyState")
	subclassCallback  uintptr
	panes             = make(map[uintptr]*Pane) // Owned by the UI thread.
)

func init() {
	subclassCallback = syscall.NewCallback(windowProc)
}

type Library struct {
	module      windows.Handle
	createLexer uintptr
}

func Load() (*Library, error) {
	scintilla, _, err := winruntime.LoadEmbedded("Scintilla.dll", scintillaDLL)
	if err != nil {
		return nil, err
	}
	lexilla, _, err := winruntime.LoadEmbedded("Lexilla.dll", lexillaDLL)
	if err != nil {
		return nil, err
	}
	createLexer, err := windows.GetProcAddress(lexilla, "CreateLexer")
	if err != nil {
		return nil, err
	}
	return &Library{module: scintilla, createLexer: createLexer}, nil
}

type Pane struct {
	hwnd     uintptr
	shortcut func(Shortcut)
}

func (lib *Library) NewPane(parent uintptr, text string, dpi int32, d2d bool, shortcut func(Shortcut)) (*Pane, error) {
	hwnd := wapi.CreateWindowEx(0, "Scintilla", "SQL editor", xcc.WS_CHILD|xcc.WS_TABSTOP|xcc.WS_CLIPSIBLINGS,
		0, 0, 0, 0, parent, 0, uintptr(lib.module), 0)
	if hwnd == 0 {
		return nil, fmt.Errorf("创建 Scintilla 窗口失败")
	}
	pane := &Pane{hwnd: hwnd, shortcut: shortcut}
	if ok, _, err := setWindowSubclass.Call(hwnd, subclassCallback, 1, 0); ok == 0 {
		wapi.DestroyWindow(hwnd)
		return nil, fmt.Errorf("注册编辑器快捷键: %w", err)
	}
	panes[hwnd] = pane
	name, _ := windows.BytePtrFromString("sql")
	lexer, _, _ := syscall.SyscallN(lib.createLexer, uintptr(unsafe.Pointer(name)))
	runtime.KeepAlive(name)
	if lexer == 0 {
		wapi.DestroyWindow(hwnd)
		return nil, fmt.Errorf("创建 SQL 词法器失败")
	}
	pane.send(sciSetILexer, 0, lexer)
	pane.configure(text, dpi, d2d)
	return pane, nil
}

func (p *Pane) configure(text string, dpi int32, d2d bool) {
	if d2d {
		p.send(sciSetTechnology, 1, 0) // SC_TECHNOLOGY_DIRECTWRITE
	}
	p.send(sciSetCodePage, 65001, 0)
	p.send(sciSetTabWidth, 4, 0)
	p.sendString(sciStyleSetFont, styleDefault, "Consolas")
	p.send(sciStyleSetSize, styleDefault, 12)
	p.send(sciStyleSetFore, styleDefault, uintptr(xc.RGB(218, 226, 238)))
	p.send(sciStyleSetBack, styleDefault, uintptr(xc.RGB(14, 21, 32)))
	p.send(sciStyleClearAll, 0, 0)
	p.send(sciStyleSetFore, styleLineNumber, uintptr(xc.RGB(118, 139, 167)))
	p.send(sciStyleSetBack, styleLineNumber, uintptr(xc.RGB(19, 29, 44)))
	p.send(sciSetMarginType, 0, 1) // SC_MARGIN_NUMBER
	p.send(sciSetMarginWidth, 0, uintptr(42*dpi/96))
	p.send(sciSetMarginWidth, 1, 0)
	p.send(sciSetMarginLeft, 0, uintptr(14*dpi/96))
	p.send(sciSetMarginRight, 0, uintptr(14*dpi/96))
	p.send(sciSetScrollWidth, 1, 0)
	p.send(sciTrackScrollWidth, 1, 0)
	p.send(sciSetCaretFore, uintptr(xc.RGB(219, 231, 250)), 0)
	p.send(sciSetSelBack, 1, uintptr(xc.RGB(45, 69, 101)))
	p.send(sciSetCaretLineBack, uintptr(xc.RGB(22, 33, 50)), 0)
	p.send(sciShowCaretLine, 1, 0)
	for style, color := range map[uintptr]uint32{
		1: xc.RGB(124, 147, 173), 2: xc.RGB(124, 147, 173), // Comments.
		4: xc.RGB(255, 204, 136),                           // Numbers.
		5: xc.RGB(128, 183, 255),                           // Keywords.
		6: xc.RGB(153, 219, 179), 7: xc.RGB(153, 219, 179), // Strings.
	} {
		p.send(sciStyleSetFore, style, uintptr(color))
	}
	p.sendString(sciSetKeywords, 0, "as asc by count desc from group limit order select where")
	p.sendString(sciSetText, 0, text)
	p.send(sciEmptyUndoBuffer, 0, 0)
}

func (p *Pane) Resize(x, y, width, height int32) {
	wapi.MoveWindow(p.hwnd, x, y, width, height, true)
}

func (p *Pane) Show()  { wapi.ShowWindow(p.hwnd, xcc.SW_SHOW) }
func (p *Pane) Hide()  { wapi.ShowWindow(p.hwnd, xcc.SW_HIDE) }
func (p *Pane) Focus() { wapi.SetFocus(p.hwnd) }

// HasSQLHighlight checks the first word of the demo's sample, SELECT.
func (p *Pane) HasSQLHighlight() bool {
	p.send(sciColourise, 0, ^uintptr(0))
	return p.send(sciGetStyleAt, 0, 0) == 5
}

func (p *Pane) send(message uint32, wParam, lParam uintptr) int {
	return wapi.SendMessageW(p.hwnd, message, wParam, lParam)
}

func (p *Pane) sendString(message uint32, wParam uintptr, text string) {
	ptr, _ := windows.BytePtrFromString(text)
	p.send(message, wParam, uintptr(unsafe.Pointer(ptr)))
	runtime.KeepAlive(ptr)
}

func windowProc(hwnd, message, wParam, lParam, id, _ uintptr) uintptr {
	switch message {
	case wmKeyDown:
		var shortcut Shortcut
		switch {
		case wParam == vkF5:
			shortcut = TestShortcut
		case wParam == vkTab && keyDown(vkControl):
			shortcut = NextTab
			if keyDown(vkShift) {
				shortcut = PreviousTab
			}
		}
		if pane := panes[hwnd]; shortcut != 0 && pane != nil {
			if lParam&(1<<30) == 0 {
				pane.shortcut(shortcut)
			}
			return 0
		}
	case wmChar:
		if wParam == vkTab && keyDown(vkControl) {
			return 0
		}
	case wmNCDestroy:
		delete(panes, hwnd)
		removeSubclass.Call(hwnd, subclassCallback, id)
	}
	result, _, _ := defSubclass.Call(hwnd, message, wParam, lParam)
	return result
}

func keyDown(key uintptr) bool {
	state, _, _ := getKeyState.Call(key)
	return state&0x8000 != 0
}
