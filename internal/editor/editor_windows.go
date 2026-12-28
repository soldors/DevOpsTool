package editor

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"

	"opstool/internal/winruntime"
)

const (
	sciSetText                = 2181
	sciGetText                = 2182
	sciGetTextLength          = 2183
	sciGetDocPointer          = 2357
	sciSetDocPointer          = 2358
	sciCreateDocument         = 2375
	sciAddRefDocument         = 2376
	sciReleaseDocument        = 2377
	sciSetCodePage            = 2037
	sciSetILexer              = 4033
	sciSetKeywords            = 4005
	sciSetTechnology          = 2630
	sciSetMarginWidth         = 2242
	sciGetLineCount           = 2154
	sciSetIndent              = 2122
	sciSetUseTabs             = 2124
	sciSetLineIndentation     = 2126
	sciGetLineIndentation     = 2127
	sciGetLineIndentPosition  = 2128
	sciGetLineEndPosition     = 2136
	sciSetTabIndents          = 2260
	sciSetBackSpaceUnIndents  = 2262
	sciGetCharAt              = 2007
	sciBraceHighlight         = 2351
	sciBraceBadLight          = 2352
	sciBraceMatch             = 2353
	sciBeginUndoAction        = 2078
	sciEndUndoAction          = 2079
	sciReplaceSel             = 2170
	sciTextWidth              = 2276
	sciGetEOLMode             = 2030
	sciSetEOLMode             = 2031
	sciGetCodePage            = 2137
	sciGetMarginWidth         = 2243
	sciUndo                   = 2176
	styleDefault              = 32
	sciSetMarginType          = 2240
	sciStyleClearAll          = 2050
	sciStyleSetFore           = 2051
	sciStyleSetBack           = 2052
	sciStyleSetSizeFractional = 2061
	sciStyleSetFont           = 2056
	sciTextHeight             = 2279
	sciSetExtraAscent         = 2525
	sciStyleSetItalic         = 2054
	sciSetExtraDescent        = 2527

	scElementSelectionBackground     = 11
	scElementInactiveSelectionColour = 17
	sciSetIndicatorCurrent           = 2500
	sciHideSelection                 = 2162
	sciIndicatorFillRange            = 2504
	sciIndicatorClearRange           = 2505
	findIndicator                    = 8
	executionIndicator               = 9
	indicStraightBox                 = 8
	sciIndicSetStyle                 = 2080
	sciIndicSetFore                  = 2082
	sciIndicSetUnder                 = 2510
	sciIndicSetAlpha                 = 2523
	sciIndicSetOutlineAlpha          = 2558
	sciSetCaretFore                  = 2069
	sciSetTabWidth                   = 2036
	sciSetMarginLeft                 = 2155
	sciPointXFromPosition            = 2164
	sciPointYFromPosition            = 2165
	sciLineFromPosition              = 2166
	sciPositionFromLine              = 2167
	sciGetFirstVisibleLine           = 2152
	sciTextHeightForLine             = 2279
	sciSetMarginBackN                = 2252
	sciSetCaretWidth                 = 2188
	sciSetCaretLineVisibleAlways     = 2655 // SCI_SETCARETLINEVISIBLEALWAYS. 2519 copies the current line.
	sciSetVScrollbar                 = 2280
	sciSetHScrollbar                 = 2130
	sciSetScrollWidth                = 2274
	sciGetScrollWidth                = 2275
	sciSetScrollWidthTracking        = 2516
	sciGetXOffset                    = 2398
	sciSetXOffset                    = 2397
	sciGetMarginWidthN               = 2243
	sciDocLineFromVisible            = 2221
	sciVisibleFromDocLine            = 2220
	sciWrapCount                     = 2235
	sciSetWrapMode                   = 2268
	sciLinesOnScreen                 = 2370
	sciGetEndAtLastLine              = 2278
	marginTypeBack                   = 2
	sciSetMarginRight                = 2157
	sciTrackScrollWidth              = 2516
	sciSetCaretLineBack              = 2098
	sciShowCaretLine                 = 2096
	sciEmptyUndoBuffer               = 2175
	sciGetStyleAt                    = 2010
	sciColourise                     = 4003
	sciSetRedraw                     = 2011
	sciSetBufferedDraw               = 2035
	sciSetPhasesDraw                 = 2674
	sciSetFoldMarginColour           = 2290
	sciSetFoldMarginHiColour         = 2291
	sciSetWhitespaceFore             = 2084
	sciSetMarkerFore                 = 2041
	sciSetMarkerBack                 = 2042
	styleBraceLight                  = 34
	styleBraceBad                    = 35
	styleIndentGuide                 = 37
	markerFolderEnd                  = 25
	markerFolderOpenMid              = 26
	markerFolderMidTail              = 27
	markerFolderTail                 = 28
	markerFolderSub                  = 29
	markerFolder                     = 30
	markerFolderOpen                 = 31
	sciGotoPos                       = 2025
	sciSetSel                        = 2160
	sciGetCurrentPos                 = 2008
	sciGetAnchor                     = 2009
	sciGetSelectionStart             = 2143
	sciGetSelectionEnd               = 2145
	sciGetSelText                    = 2161
	sciGetColumn                     = 2129
	sciSetFirstVisibleLine           = 2613
	sciSetFontQuality                = 2611
	sciGetFontQuality                = 2612
	sciGetTechnology                 = 2631
	fontQualityLCDOptimized          = 3
	technologyDefault                = 0
	technologyDirectWrite            = 1
	styleLineNumber                  = 33

	wmKeyDown   = 0x0100
	wmChar      = 0x0102
	wmNCDestroy = 0x0082
	vkShift     = 0x10
	vkControl   = 0x11
	vkTab       = 0x09
	vkUp        = 0x26
	vkDown      = 0x28
	vkPrior     = 0x21
	vkNext      = 0x22
	vkF5        = 0x74
	vkF         = 0x46
	vkU         = 0x55
	vkH         = 0x48
	vkOem2      = 0xBF
	vkEscape    = 0x1B
	vkEnter     = 0x0D
)

type Shortcut uint8

const (
	TestShortcut Shortcut = iota + 1
	NextTab
	PreviousTab
	RunQuery // F5 与 Ctrl+Enter 转发同一运行意图
	Find
	Escape
	FormatQuery // Ctrl+Shift+F：格式化选区或全文
	ToggleComment
	CycleCase
	HistorySearch
)

var (
	commonControls    = windows.NewLazySystemDLL("comctl32.dll")
	setWindowSubclass = commonControls.NewProc("SetWindowSubclass")
	removeSubclass    = commonControls.NewProc("RemoveWindowSubclass")
	defSubclass       = commonControls.NewProc("DefSubclassProc")
	getKeyState       = windows.NewLazySystemDLL("user32.dll").NewProc("GetKeyState")
	dwriteFactoryProc = windows.NewLazySystemDLL("dwrite.dll").NewProc("DWriteCreateFactory")
	editorGetDC       = windows.NewLazySystemDLL("user32.dll").NewProc("GetDC")
	editorReleaseDC   = windows.NewLazySystemDLL("user32.dll").NewProc("ReleaseDC")
	editorInvalidate  = windows.NewLazySystemDLL("user32.dll").NewProc("InvalidateRect")
	editorDeviceCaps  = windows.NewLazySystemDLL("gdi32.dll").NewProc("GetDeviceCaps")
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
	lexerName string
	// SurfaceColors supplies workspace and gutter RGB on every theme or font refresh.
	SurfaceColors    func() (workspace, gutter uint32)
	lib              *Library
	technology       int
	hwnd             uintptr
	shortcut         func(Shortcut) bool
	bounds           wapi.RECT
	completion       func(CompletionEvent, string)
	customCompletion bool
	completionNav    func(kind int) bool
	contextMenu      func(x, y int32, inSelection bool)
	nativeDismiss    func()
	// OnTabExpand 返回 true 表示已消费 Tab（短语展开）；未命中时由调用方放行默认缩进。
	OnTabExpand                                   func() bool
	sendHook                                      func(uint32, uintptr, uintptr) int
	scrollChanged                                 func()
	vBar, hBar, cornerBar                         uintptr
	revision                                      uint64
	updatingList, composing, ignoreCompletionChar bool
	compositionRevision                           uint64
	gutterDPI                                     int32
	gutterDigits                                  int
	braceCaret                                    int
	braceRevision                                 uint64
	braceCache                                    bool
	findFocusOverride                             bool
	dark                                          bool
	execStart, execEnd                            int
	findRanges                                    [][2]int
	fontFace                                      string
	fontSize                                      int32
	fontQuality                                   int
	tabWidth                                      int
	noAutoIndent, wordWrap                        bool
	dpi                                           int32
}

// directWriteAvailable reports whether the OS exposes DirectWrite. Scintilla
// falls back to GDI technology automatically when rendering cannot be created.
func directWriteAvailable() bool {
	return dwriteFactoryProc.Find() == nil
}

func (lib *Library) NewPane(parent uintptr, text string, dpi int32, d2d bool, shortcut func(Shortcut) bool) (*Pane, error) {
	hwnd := wapi.CreateWindowEx(0, "Scintilla", "SQL editor", xcc.WS_CHILD|xcc.WS_TABSTOP|xcc.WS_CLIPSIBLINGS,
		0, 0, 0, 0, parent, 0, uintptr(lib.module), 0)
	if hwnd == 0 {
		return nil, fmt.Errorf("创建 Scintilla 窗口失败")
	}
	pane := &Pane{hwnd: hwnd, shortcut: shortcut, fontFace: "Consolas", fontSize: 13, lib: lib}
	pane.send(2371, 0, 0) // SCI_USEPOPUP(SC_POPUP_NEVER)：禁用原生右键菜单
	if ok, _, err := setWindowSubclass.Call(hwnd, subclassCallback, 1, 0); ok == 0 {
		wapi.DestroyWindow(hwnd)
		return nil, fmt.Errorf("注册编辑器快捷键: %w", err)
	}
	panes[hwnd] = pane
	nameEditor(hwnd)
	if err := pane.AttachSQLLexer(); err != nil {
		wapi.DestroyWindow(hwnd)
		return nil, err
	}
	pane.configure(text, dpi, d2d)
	return pane, nil
}

func (p *Pane) configure(text string, dpi int32, d2d bool) {
	p.dpi = dpi
	if d2d && directWriteAvailable() {
		p.send(sciSetTechnology, technologyDirectWrite, 0) // SC_TECHNOLOGY_DIRECTWRITE
		if p.send(sciGetTechnology, 0, 0) != technologyDirectWrite {
			// Keep the default GDI technology on stripped-down systems where
			// DirectWrite could not be initialised.
			p.send(sciSetTechnology, technologyDefault, 0)
		}
	}
	p.technology = int(p.send(sciGetTechnology, 0, 0))
	p.send(sciSetCodePage, 65001, 0)
	// 原生滚动条隐藏，由外层 6px 自绘滚动条接管；水平宽度按最长行动态跟踪。
	p.send(sciSetVScrollbar, 0, 0)
	p.send(sciSetHScrollbar, 0, 0)
	p.send(sciSetScrollWidthTracking, 1, 0)
	p.send(sciSetScrollWidth, 1, 0)
	p.tabWidth = 2
	p.applyIndentation()
	p.send(sciSetTabIndents, 1, 0)
	p.send(sciSetBackSpaceUnIndents, 1, 0)
	p.ApplyTheme(false, dpi)
	p.SetText(text)
	p.send(sciEmptyUndoBuffer, 0, 0)
}

// SetTechnology switches Scintilla's rendering technology and returns the
// technology that ended up active. WM_PRINTCLIENT capture paths can request
// GDI (0) because the DirectWrite backend does not paint into caller DCs.
func (p *Pane) SetTechnology(technology int) int {
	if technology == technologyDirectWrite && !directWriteAvailable() {
		technology = technologyDefault
	}
	p.send(sciSetTechnology, uintptr(technology), 0)
	p.technology = int(p.send(sciGetTechnology, 0, 0))
	buffered := uintptr(1)
	if p.technology == technologyDirectWrite {
		buffered = 0
	}
	p.send(sciSetBufferedDraw, buffered, 0)
	if p.hwnd != 0 {
		editorInvalidate.Call(p.hwnd, 0, 0)
	}
	return p.technology
}

// Technology 返回当前实际生效的 Scintilla 渲染技术（0=GDI，1=DirectWrite）。
func (p *Pane) Technology() int { return p.technology }

const (
	TechnologyDefault     = technologyDefault
	TechnologyDirectWrite = technologyDirectWrite
)

// SetPreferences 更新字体、缩进和换行，不替换文档或选区。
func (p *Pane) SetPreferences(face string, size int32, autoIndent, wrap bool, dpi int32) {
	p.noAutoIndent = !autoIndent
	if p.fontFace != face || p.fontSize != size {
		p.fontFace, p.fontSize = face, size
		p.ApplyTheme(p.dark, dpi)
	}
	if p.wordWrap != wrap {
		p.wordWrap = wrap
		var mode uintptr
		if wrap {
			mode = 1 // SC_WRAP_WORD
			p.send(sciSetXOffset, 0, 0)
		}
		p.send(sciSetWrapMode, mode, 0)
	}
}

// Options is the runtime editor appearance/behavior snapshot.
type Options struct {
	Font        string
	FontSize    int
	TabWidth    int
	LineNumbers bool
	WordWrap    bool
	FontQuality int
}

// SetEditorOptions applies the runtime editor options.
func (p *Pane) SetEditorOptions(opt Options) {
	size := int32(opt.FontSize)
	if size <= 0 {
		size = p.fontSize
	}
	face := opt.Font
	if face == "" {
		face = p.fontFace
	}
	p.SetPreferences(face, size, true, opt.WordWrap, p.dpi)
	if opt.FontQuality > 0 {
		p.fontQuality = opt.FontQuality
		p.send(sciSetFontQuality, uintptr(opt.FontQuality), 0)
	}
	tab := opt.TabWidth
	if tab != 2 && tab != 4 {
		tab = 4
	}
	p.tabWidth = tab
	p.applyIndentation()
}

// Scintilla stores indentation on each document, including inactive tabs.
func (p *Pane) applyIndentation() {
	p.send(sciSetTabWidth, uintptr(p.tabWidth), 0)
	p.send(sciSetIndent, uintptr(p.tabWidth), 0)
	p.send(sciSetUseTabs, 0, 0)
}

// rgb 把 RGB 三元组打包成 Win32 COLORREF 值（0x00BBGGRR）。
// 本包刻意不依赖 xcgui：用纯位运算替代 xc.RGB，语义完全一致（去 Alpha）。
func rgb(r, g, b byte) uint32 {
	return uint32(r) | uint32(g)<<8 | uint32(b)<<16
}

// toColorRef converts 0xRRGGBB/0xAARRGGBB to COLORREF, dropping alpha.
func toColorRef(v uint32) uintptr {
	return uintptr(rgb(byte(v>>16), byte(v>>8), byte(v)))
}

// SetAccent applies the active theme accent to caret and selection.
func (p *Pane) SetAccent(caret, selBack uint32) {
	p.send(sciSetCaretFore, toColorRef(caret), 0)
	if selBack == 0 {
		if p.dark {
			selBack = 0x1E3A5F
		} else {
			selBack = 0xDBEAFE
		}
	}
	// Keep syntax colors. The unfocused selection stays visible when the
	// toolbar or results take focus, with a smaller tint than the active one.
	p.send(sciSetElementColour, scElementSelectionBackground, 0xFF000000|toColorRef(mixEditorColor(selBack, caret, 23)))
	p.send(sciSetElementColour, scElementInactiveSelectionColour, 0xFF000000|toColorRef(mixEditorColor(selBack, caret, 7)))
	p.send(sciIndicSetFore, executionIndicator, toColorRef(caret))
}

func mixEditorColor(base, tint, percent uint32) uint32 {
	var color uint32
	for _, shift := range []uint{16, 8, 0} {
		a, b := base>>shift&0xff, tint>>shift&0xff
		color |= ((a*(100-percent) + b*percent + 50) / 100) << shift
	}
	return color
}

// SetExecutionRange marks the statement currently being executed.
func (p *Pane) SetExecutionRange(start, end int) {
	p.ClearExecutionRange()
	if start < 0 || end <= start {
		return
	}
	p.execStart, p.execEnd = start, end
	p.send(sciIndicSetStyle, executionIndicator, indicStraightBox)
	p.send(sciIndicSetUnder, executionIndicator, 1)
	p.send(sciIndicSetAlpha, executionIndicator, 24)
	p.send(sciIndicSetOutlineAlpha, executionIndicator, 96)
	p.send(sciSetIndicatorCurrent, executionIndicator, 0)
	p.send(sciIndicatorFillRange, uintptr(start), uintptr(end-start))
}

// ClearExecutionRange clears the execution indicator.
func (p *Pane) ClearExecutionRange() {
	if p.execEnd > p.execStart {
		p.send(sciSetIndicatorCurrent, executionIndicator, 0)
		p.send(sciIndicatorClearRange, uintptr(p.execStart), uintptr(p.execEnd-p.execStart))
	}
	p.execStart, p.execEnd = 0, 0
}

// SetFindRanges highlights all find matches.
func (p *Pane) SetFindRanges(ranges [][]int) {
	p.ClearFindRanges()
	for _, r := range ranges {
		if len(r) >= 2 {
			p.findRanges = append(p.findRanges, [2]int{r[0], r[1]})
		}
	}
	alpha, outlineAlpha := uintptr(95), uintptr(180)
	if p.dark {
		alpha, outlineAlpha = 110, 200
	}
	p.send(sciIndicSetStyle, findIndicator, indicStraightBox)
	p.send(sciIndicSetFore, findIndicator, toColorRef(0xEAB308))
	p.send(sciIndicSetAlpha, findIndicator, alpha)
	p.send(sciIndicSetOutlineAlpha, findIndicator, outlineAlpha)
	p.SetFindSelectionVisible(true)
	p.send(sciSetIndicatorCurrent, findIndicator, 0)
	for _, r := range p.findRanges {
		if r[1] > r[0] {
			p.send(sciIndicatorFillRange, uintptr(r[0]), uintptr(r[1]-r[0]))
		}
	}
}

// SetFindSelectionVisible keeps the editor selection visible while the find bar
// input owns focus (SCI_HIDESELECTION(false)); current-hit color stays the theme's
// selection color plus the high-alpha find indicator, so theme colors stay intact.
func (p *Pane) SetFindSelectionVisible(active bool) {
	if p == nil || p.findFocusOverride == active {
		return
	}
	p.findFocusOverride = active
	if active {
		p.send(sciHideSelection, 0, 0)
	} else {
		p.send(sciHideSelection, 1, 0)
	}
}

// ClearFindRanges clears all find indicators.
func (p *Pane) ClearFindRanges() {
	p.SetFindSelectionVisible(false)
	if len(p.findRanges) != 0 {
		p.send(sciSetIndicatorCurrent, findIndicator, 0)
	}
	for _, r := range p.findRanges {
		if r[1] > r[0] {
			p.send(sciIndicatorClearRange, uintptr(r[0]), uintptr(r[1]-r[0]))
		}
	}
	p.findRanges = nil
}

// ApplyTheme 按浅/深主题重新配置编辑器配色、字体与行号（D06）。
// 正文 13 逻辑像素、行号 11 逻辑像素，颜色取自界面规范。
func (p *Pane) ApplyTheme(dark bool, dpi int32) {
	p.dpi = dpi
	// 整个换肤过程禁止 Scintilla 自绘，最后一次性恢复并重着色。
	p.send(sciSetRedraw, 0, 0)
	defer p.send(sciSetRedraw, 1, 0)
	buffered := uintptr(1)
	if p.technology == technologyDirectWrite {
		buffered = 0
	}
	p.send(sciSetBufferedDraw, buffered, 0)
	p.send(sciSetPhasesDraw, 1, 0) // SC_PHASES_TWO
	// 正文与注释等前景/背景。
	var (
		fg, bg, caret, selBack, lineBack                   uint32
		lineFg, lineBg, comment, number, keyword, strColor uint32
		functionColor, operatorColor                       uint32
	)
	if dark {
		fg, bg = 0xD5DBE5, 0x12171E
		caret, selBack = 0x7C78F8, 0x222643
		lineBack = 0x1C2330
		lineFg, lineBg = 0x556070, 0x141920
		comment, number, keyword, strColor = 0x5F6A7D, 0xF78C6C, 0xC792EA, 0xC3E88D
		functionColor = 0x82AAFF
		operatorColor = 0x89DDFF
	} else {
		fg, bg = 0x383A42, 0xFFFFFF
		caret, selBack = 0x4F46E5, 0xEDEEFF
		lineBack = 0xF6F8FC
		lineFg, lineBg = 0x9AA3B2, 0xF8F9FB
		comment, number, keyword, strColor = 0xA0A1A7, 0x986801, 0xA626A4, 0x50A14F
		functionColor = 0x4078F2
		operatorColor = 0x0184BC
	}
	if p.SurfaceColors != nil {
		bg, lineBg = p.SurfaceColors()
	}
	p.send(sciSetCodePage, 65001, 0)
	quality := p.fontQuality
	if quality <= 0 {
		quality = fontQualityLCDOptimized
	}
	p.send(sciSetFontQuality, uintptr(quality), 0)
	// Scintilla converts points using its device context DPI. A forced workbench
	// DPI changes the target size while leaving that device context unchanged.
	p.dark = dark
	deviceDPI := p.deviceDPI(dpi)
	face, size := p.fontFace, p.fontSize
	if face == "" {
		face = "Consolas"
	}
	if size == 0 {
		size = 13
	}
	editorFontSize := scintillaPointSize(size, dpi, deviceDPI)
	lineNumberFontSize := scintillaPointSize(max(9, size-2), dpi, deviceDPI)
	p.sendString(sciStyleSetFont, styleDefault, face)
	p.send(sciStyleSetSizeFractional, styleDefault, editorFontSize)
	p.send(sciStyleSetFore, styleDefault, uintptr(rgb(byte(fg>>16), byte(fg>>8), byte(fg))))
	p.send(sciStyleSetBack, styleDefault, uintptr(rgb(byte(bg>>16), byte(bg>>8), byte(bg))))
	p.send(sciStyleClearAll, 0, 0)
	p.send(sciStyleSetSizeFractional, styleLineNumber, lineNumberFontSize)
	p.send(sciStyleSetFore, styleLineNumber, uintptr(rgb(byte(lineFg>>16), byte(lineFg>>8), byte(lineFg))))
	p.send(sciStyleSetBack, styleLineNumber, uintptr(rgb(byte(lineBg>>16), byte(lineBg>>8), byte(lineBg))))
	p.send(sciSetExtraAscent, 0, 0)
	p.send(sciSetExtraDescent, 0, 0)
	linePadding := max(0, int((21*dpi+48)/96)-p.send(sciTextHeight, 0, 0))
	p.send(sciSetExtraAscent, uintptr(linePadding/2), 0)
	p.send(sciSetExtraDescent, uintptr(linePadding-linePadding/2), 0)
	p.send(sciSetMarginType, 0, 1) // SC_MARGIN_NUMBER
	p.gutterDPI, p.gutterDigits = dpi, 0
	p.braceCache = false
	p.UpdateGutterWidth()
	// 行号槽与代码区之间 1px 分割线（Margin 1 作为背景色窄边）。
	separator := 0xE4E8EE
	if dark {
		separator = 0x252D3A
	}
	p.send(sciSetMarginType, 1, marginTypeBack)
	p.send(sciSetMarginWidth, 1, 1)
	p.send(sciSetMarginBackN, 1, uintptr(rgb(byte(separator>>16), byte(separator>>8), byte(separator))))
	p.send(sciSetMarginLeft, 0, uintptr((12*dpi+48)/96))
	p.send(sciSetMarginRight, 0, uintptr((8*dpi+48)/96))
	p.send(sciSetScrollWidth, 1, 0)
	p.send(sciTrackScrollWidth, 1, 0)
	p.SetAccent(caret, selBack)
	p.send(sciSetCaretLineBack, uintptr(rgb(byte(lineBack>>16), byte(lineBack>>8), byte(lineBack))), 0)
	p.send(sciShowCaretLine, 1, 0)
	p.send(sciSetCaretLineVisibleAlways, 1, 0)
	p.send(sciSetCaretWidth, 2, 0)
	if p.lexerName == "" || p.lexerName == "sql" {
		for style, color := range map[uintptr]uint32{
			1:  rgb(byte(comment>>16), byte(comment>>8), byte(comment)),
			2:  rgb(byte(comment>>16), byte(comment>>8), byte(comment)),
			3:  rgb(byte(comment>>16), byte(comment>>8), byte(comment)),
			4:  rgb(byte(number>>16), byte(number>>8), byte(number)),
			5:  rgb(byte(keyword>>16), byte(keyword>>8), byte(keyword)),
			6:  rgb(byte(strColor>>16), byte(strColor>>8), byte(strColor)),
			7:  rgb(byte(strColor>>16), byte(strColor>>8), byte(strColor)),
			8:  rgb(byte(strColor>>16), byte(strColor>>8), byte(strColor)),
			10: rgb(byte(operatorColor>>16), byte(operatorColor>>8), byte(operatorColor)),
			11: rgb(byte(fg>>16), byte(fg>>8), byte(fg)),
			12: rgb(byte(strColor>>16), byte(strColor>>8), byte(strColor)),
			13: rgb(byte(strColor>>16), byte(strColor>>8), byte(strColor)),
			14: rgb(byte(fg>>16), byte(fg>>8), byte(fg)),
			15: rgb(byte(fg>>16), byte(fg>>8), byte(fg)),
			16: rgb(byte(functionColor>>16), byte(functionColor>>8), byte(functionColor)),
			17: rgb(byte(functionColor>>16), byte(functionColor>>8), byte(functionColor)),
			34: rgb(byte(functionColor>>16), byte(functionColor>>8), byte(functionColor)),
			35: rgb(0xd4, 0x45, 0x38),
		} {
			p.send(sciStyleSetFore, style, uintptr(color))
		}
	} else {
		styles := map[string][][]uintptr{
			"bash":  {{2}, {4, 9, 10}, {5, 6, 11, 12, 13}, {3}},
			"props": {{1}, {2, 3, 5}, {4}, nil},
			"json":  {{6, 7}, {4, 11, 12}, {2, 3, 9, 10}, {1}},
			"xml":   {{9, 20}, {1, 2, 3, 4, 8, 11, 12}, {6, 7, 19}, {5}},
			"yaml":  {{1}, {2, 3, 6, 9}, {5, 7}, {4}},
		}
		for i, ids := range styles[p.lexerName] {
			for _, id := range ids {
				color := []uint32{comment, keyword, strColor, number}[i]
				p.send(sciStyleSetFore, id, uintptr(rgb(byte(color>>16), byte(color>>8), byte(color))))
				if i == 0 {
					p.send(sciStyleSetItalic, id, 1)
				}
			}
		}
	}
	// 行号、缩进线、括号匹配与折叠边距：暗色下不再残留白块/白线。
	p.send(sciStyleSetFore, styleLineNumber, uintptr(rgb(byte(lineFg>>16), byte(lineFg>>8), byte(lineFg))))
	p.send(sciStyleSetBack, styleLineNumber, uintptr(rgb(byte(lineBg>>16), byte(lineBg>>8), byte(lineBg))))
	p.send(sciStyleSetFore, styleIndentGuide, uintptr(rgb(byte(separator>>16), byte(separator>>8), byte(separator))))
	p.send(sciStyleSetBack, styleIndentGuide, uintptr(rgb(byte(bg>>16), byte(bg>>8), byte(bg))))
	p.send(sciStyleSetFore, styleBraceLight, uintptr(rgb(byte(functionColor>>16), byte(functionColor>>8), byte(functionColor))))
	p.send(sciStyleSetFore, styleBraceBad, uintptr(rgb(0xd4, 0x45, 0x38)))
	p.send(sciSetFoldMarginColour, 1, uintptr(rgb(byte(lineBg>>16), byte(lineBg>>8), byte(lineBg))))
	p.send(sciSetFoldMarginHiColour, 1, uintptr(rgb(byte(lineBg>>16), byte(lineBg>>8), byte(lineBg))))
	for marker := uintptr(markerFolderEnd); marker <= markerFolderOpen; marker++ {
		p.send(sciSetMarkerFore, marker, uintptr(rgb(byte(lineFg>>16), byte(lineFg>>8), byte(lineFg))))
		p.send(sciSetMarkerBack, marker, uintptr(rgb(byte(lineBg>>16), byte(lineBg>>8), byte(lineBg))))
	}
	p.send(sciSetWhitespaceFore, 1,
		uintptr(rgb(byte(separator>>16), byte(separator>>8), byte(separator))))
	if p.lexerName == "" || p.lexerName == "sql" {
		// 注释斜体（原型注释为 italic）。
		for _, style := range []uintptr{1, 2, 3} {
			p.send(sciStyleSetItalic, style, 1)
		}
		p.sendString(sciSetKeywords, 0, sqlKeywordList0)
		p.sendString(sciSetKeywords, 1, sqlKeywordList1)
	} else {
		words := map[string]string{"bash": "if then else elif fi for while in do done case esac function export local return echo exit unset readonly source break continue", "json": "true false null", "yaml": "true false null yes no on off"}
		p.sendString(sciSetKeywords, 0, words[p.lexerName])
	}
	p.send(sciColourise, 0, ^uintptr(0))
}

const (
	sqlKeywordList0 = "add all alter and any as asc begin between by case check column commit constraint create cross current_date database declare default delete desc distinct drop else end exec execute exists fetch for foreign from full grant group having in index inner insert intersect into is join key left like limit not null offset on or order outer over partition primary procedure references return revoke right rollback select set table then to top transaction trigger truncate union unique update values view when where with"
	sqlKeywordList1 = "abs avg cast ceil coalesce concat convert count dateadd datediff decode floor instr length lower lpad ltrim max min mod now nvl nvl2 rank replace round row_number rpad rtrim substr sum sysdate systimestamp to_char to_date to_number trim trunc upper"
)

// DocPointer 返回当前挂载的 Scintilla 文档指针。
func (p *Pane) DocPointer() uintptr { return uintptr(p.send(sciGetDocPointer, 0, 0)) }

// CreateDocument 创建一个引用计数为 1 的独立空文档。
func (p *Pane) CreateDocument() uintptr { return uintptr(p.send(sciCreateDocument, 0, 0)) }

// AddRefDocument / ReleaseDocument 调整文档引用计数（doc==0 时为空操作）。
func (p *Pane) AddRefDocument(doc uintptr) {
	if doc != 0 {
		p.send(sciAddRefDocument, 0, doc)
	}
}
func (p *Pane) ReleaseDocument(doc uintptr) {
	if doc != 0 {
		p.send(sciReleaseDocument, 0, doc)
	}
}

func LexerNameForFilename(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".sql":
		return "sql"
	case ".bash", ".sh", ".zsh":
		return "bash"
	case ".json":
		return "json"
	case ".xml", ".html", ".xhtml", ".wsdl", ".pom":
		return "xml"
	case ".yaml", ".yml":
		return "yaml"
	case ".ini", ".conf", ".cfg", ".properties", ".cnf", ".env", ".service":
		return "props"
	}
	return "null"
}
func (p *Pane) AttachLexerForFilename(filename string) {
	if p.lib == nil || p.lib.createLexer == 0 {
		return
	}
	for _, kind := range []string{LexerNameForFilename(filename), "null"} {
		name, _ := windows.BytePtrFromString(kind)
		lexer, _, _ := syscall.SyscallN(p.lib.createLexer, uintptr(unsafe.Pointer(name)))
		runtime.KeepAlive(name)
		if lexer == 0 && kind != "null" {
			continue
		}
		p.send(sciSetILexer, 0, lexer)
		p.lexerName = kind
		p.ApplyTheme(p.dark, p.dpi)
		return
	}
}

// AttachSQLLexer 为当前文档创建并绑定 SQL 词法器。Scintilla 5 的 ILexer
// 归属于 Document 而非 View，每个新文档首次挂载后都必须单独调用。
func (p *Pane) AttachSQLLexer() error {
	if p.lib == nil || p.lib.createLexer == 0 {
		return fmt.Errorf("创建 SQL 词法器失败")
	}
	name, _ := windows.BytePtrFromString("sql")
	lexer, _, _ := syscall.SyscallN(p.lib.createLexer, uintptr(unsafe.Pointer(name)))
	runtime.KeepAlive(name)
	if lexer == 0 {
		return fmt.Errorf("创建 SQL 词法器失败")
	}
	p.lexerName = "sql"
	p.send(sciSetILexer, 0, lexer)
	p.sendString(sciSetKeywords, 0, sqlKeywordList0)
	p.sendString(sciSetKeywords, 1, sqlKeywordList1)
	p.send(sciColourise, 0, ^uintptr(0))
	return nil
}

// SetDocPointer 将当前视图切换到已存在的文档，重置随文档变化的缓存并
// 同步行号栏与外部细滚动条。
func (p *Pane) SetDocPointer(doc uintptr) {
	p.send(sciSetDocPointer, 0, doc)
	p.send(sciSetCodePage, 65001, 0)
	p.applyIndentation()
	p.braceCaret = -1
	p.gutterDigits = 0
	p.UpdateGutterWidth()
	p.notifyScrollChanged()
}

func (p *Pane) deviceDPI(fallback int32) int32 {
	dc, _, _ := editorGetDC.Call(p.hwnd)
	if dc != 0 {
		defer editorReleaseDC.Call(p.hwnd, dc)
		dpi, _, _ := editorDeviceCaps.Call(dc, 90) // LOGPIXELSY
		if dpi > 0 {
			return int32(dpi)
		}
	}
	return fallback
}

func scintillaPointSize(logicalPx, targetDPI, deviceDPI int32) uintptr {
	divisor := 96 * deviceDPI
	return uintptr((logicalPx*7200*targetDPI + divisor/2) / divisor)
}

// GetText 读取完整正文（UTF-8）。
// TextLength returns the document byte length without copying the text.
func (p *Pane) TextLength() int { return int(p.send(sciGetTextLength, 0, 0)) }

func (p *Pane) GetText() string {
	length := p.send(sciGetTextLength, 0, 0)
	if length <= 0 {
		return ""
	}
	buf := make([]byte, length+1)
	p.send(sciGetText, uintptr(length+1), uintptr(unsafe.Pointer(&buf[0])))
	if i := indexByte(buf, 0); i >= 0 {
		return string(buf[:i])
	}
	return string(buf[:length])
}

// SetText 设置正文。
func (p *Pane) SetReadOnly(readOnly bool) {
	var flag uintptr
	if readOnly {
		flag = 1
	}
	p.send(2171 /* SCI_SETREADONLY */, flag, 0)
}

func (p *Pane) SetText(text string) {
	mode := 2 // SC_EOL_LF
	if i := strings.IndexAny(text, "\r\n"); i >= 0 && text[i] == '\r' {
		mode = 1 // SC_EOL_CR
		if i+1 < len(text) && text[i+1] == '\n' {
			mode = 0 // SC_EOL_CRLF
		}
	}
	p.send(sciSetEOLMode, uintptr(mode), 0)
	p.sendString(sciSetText, 0, text)
	p.send(sciColourise, 0, ^uintptr(0))
	p.UpdateGutterWidth()
}

// EmptyUndoBuffer 清空当前文档的撤销栈（载入新文档初始文本后使用）。
func (p *Pane) EmptyUndoBuffer() { p.send(sciEmptyUndoBuffer, 0, 0) }

// Selection 返回选区起止（字节偏移）。
func (p *Pane) Selection() (int, int) {
	return int(p.send(sciGetSelectionStart, 0, 0)), int(p.send(sciGetSelectionEnd, 0, 0))
}

// SelectedOrAllText 直接向 Scintilla 读取"当前最新"文本：
// 有选区时用 SCI_GETSELTEXT，无选区时用 SCI_GETTEXT。
// 用于"保存片段"等必须拿到编辑器最新内容（含格式化/大小写/注释改动）的场景，
// 避免读到 tab.text 里格式化前的旧 SQL。
func (p *Pane) SelectedOrAllText() string {
	start, end := p.Selection()
	if end > start {
		n := end - start
		if n <= 0 {
			return ""
		}
		buf := make([]byte, n+1)
		// SCI_GETSELTEXT(<unused>, char *text)：缓冲区指针必须放 lParam。
		got := int(p.send(sciGetSelText, 0, uintptr(unsafe.Pointer(&buf[0]))))
		if got <= 0 {
			return ""
		}
		if got > n {
			got = n
		}
		if i := indexByte(buf[:got], 0); i >= 0 {
			return string(buf[:i])
		}
		return string(buf[:got])
	}
	return p.GetText()
}

// SelectionEndpoints returns the anchor and caret as byte offsets, preserving direction.
func (p *Pane) SelectionEndpoints() (anchor, caret int) {
	return int(p.send(sciGetAnchor, 0, 0)), int(p.send(sciGetCurrentPos, 0, 0))
}

// CaretLineCol 返回光标行列（1 基）。
func (p *Pane) CaretLineCol() (int, int) {
	pos := p.send(sciGetCurrentPos, 0, 0)
	line := p.send(sciLineFromPosition, uintptr(pos), 0)
	col := p.send(sciGetColumn, uintptr(pos), 0)
	return int(line) + 1, int(col) + 1
}

// SetCaret 恢复光标位置。
func (p *Pane) SetCaret(pos int) { p.send(sciGotoPos, uintptr(pos), 0) }

// SetSelection 设置选区（字节偏移，anchor→caret），并把光标定位到 end。用于 V605 查找高亮。
func (p *Pane) SetSelection(start, end int) {
	p.send(sciSetSel, uintptr(start), uintptr(end))
}

// FirstVisibleLine 读取顶部可见行。
func (p *Pane) FirstVisibleLine() int { return int(p.send(sciGetFirstVisibleLine, 0, 0)) }

// SetFirstVisibleLine 恢复滚动位置。
func (p *Pane) SetFirstVisibleLine(line int) { p.send(sciSetFirstVisibleLine, uintptr(line), 0) }

// Destroy 销毁面板（释放编辑资源）。
func (p *Pane) Destroy() {
	if p.vBar != 0 {
		wapi.DestroyWindow(p.vBar)
	}
	if p.hBar != 0 {
		wapi.DestroyWindow(p.hBar)
	}
	if p.cornerBar != 0 {
		wapi.DestroyWindow(p.cornerBar)
	}
	wapi.DestroyWindow(p.hwnd)
}

// Hwnd returns the Scintilla child window handle.
func (p *Pane) Hwnd() uintptr { return p.hwnd }

// AttachScrollbars 绑定外层自绘滚动条，随编辑器显示/隐藏/销毁。
func (p *Pane) AttachScrollbars(vBar, hBar, corner uintptr) {
	p.vBar, p.hBar, p.cornerBar = vBar, hBar, corner
}

// SetScrollChanged 注册滚动状态变化回调（供外层同步滑块）。
func (p *Pane) SetScrollChanged(fn func()) { p.scrollChanged = fn }

func (p *Pane) notifyScrollChanged() {
	if p.scrollChanged != nil {
		p.scrollChanged()
	}
}

// ScrollVertical 返回 (firstVisible,maxFirst,pageLines)。
func (p *Pane) ScrollVertical() (int, int, int) {
	docLines := max(1, int(p.send(sciGetLineCount, 0, 0)))
	last := docLines - 1
	total := int(p.send(sciVisibleFromDocLine, uintptr(last), 0)) +
		int(p.send(sciWrapCount, uintptr(last), 0))
	page := max(1, int(p.send(sciLinesOnScreen, 0, 0)))
	endAtLast := p.send(sciGetEndAtLastLine, 0, 0) != 0
	maxFirst := verticalScrollMax(total, page, endAtLast)
	first := max(0, int(p.send(sciGetFirstVisibleLine, 0, 0)))
	return min(first, maxFirst), maxFirst, page
}

func verticalScrollMax(totalDisplay, pageLines int, endAtLast bool) int {
	if endAtLast {
		return max(0, totalDisplay-pageLines)
	}
	return max(0, totalDisplay-1)
}

func (p *Pane) SetVerticalScroll(first int) {
	p.send(sciSetFirstVisibleLine, uintptr(max(0, first)), 0)
	p.notifyScrollChanged()
}

// ScrollHorizontal 返回 (xOffset,maxX,clientWidth)。
func (p *Pane) ScrollHorizontal() (int, int, int) {
	var cr wapi.RECT
	wapi.GetClientRect(p.hwnd, &cr)
	clientW := max(1, int(cr.Right-cr.Left))
	marginW := 0
	for i := uintptr(0); i <= 4; i++ {
		marginW += int(p.send(sciGetMarginWidthN, i, 0))
	}
	textW := max(1, clientW-marginW)
	if p.wordWrap {
		return 0, 0, textW
	}
	scrollW := max(1, int(p.send(sciGetScrollWidth, 0, 0)))
	if p.send(sciGetTextLength, 0, 0) <= 0 {
		if scrollW != 1 {
			p.send(sciSetScrollWidth, 1, 0)
		}
		scrollW = textW
	}
	maxX := max(0, scrollW-textW)
	x := max(0, int(p.send(sciGetXOffset, 0, 0)))
	return min(x, maxX), maxX, textW
}

func (p *Pane) SetHorizontalScroll(x int) {
	p.send(sciSetXOffset, uintptr(max(0, x)), 0)
	p.notifyScrollChanged()
}

func indexByte(buf []byte, b byte) int {
	for i, c := range buf {
		if c == b {
			return i
		}
	}
	return -1
}

func (p *Pane) Resize(x, y, width, height int32) {
	bounds := wapi.RECT{Left: x, Top: y, Right: x + width, Bottom: y + height}
	if p.bounds != bounds && wapi.MoveWindow(p.hwnd, x, y, width, height, true) {
		p.bounds = bounds
	}
}

func (p *Pane) Show() {
	wapi.ShowWindow(p.hwnd, xcc.SW_SHOW)
	if p.vBar != 0 {
		wapi.ShowWindow(p.vBar, xcc.SW_SHOW)
	}
	if p.hBar != 0 {
		wapi.ShowWindow(p.hBar, xcc.SW_SHOW)
	}
	if p.cornerBar != 0 {
		wapi.ShowWindow(p.cornerBar, xcc.SW_SHOW)
	}
}
func (p *Pane) Hide() {
	wapi.ShowWindow(p.hwnd, xcc.SW_HIDE)
	if p.vBar != 0 {
		wapi.ShowWindow(p.vBar, xcc.SW_HIDE)
	}
	if p.hBar != 0 {
		wapi.ShowWindow(p.hBar, xcc.SW_HIDE)
	}
	if p.cornerBar != 0 {
		wapi.ShowWindow(p.cornerBar, xcc.SW_HIDE)
	}
}
func (p *Pane) Focus() { wapi.SetFocus(p.hwnd) }

// HasSQLHighlight 检查正文中是否存在被识别为 SQL 关键字（样式 5）的文字。
func (p *Pane) HasSQLHighlight() bool {
	p.send(sciColourise, 0, ^uintptr(0))
	length := p.send(sciGetTextLength, 0, 0)
	for pos := 0; pos < length; pos++ {
		if p.send(sciGetStyleAt, uintptr(pos), 0) == 5 {
			return true
		}
	}
	return false
}

func (p *Pane) send(message uint32, wParam, lParam uintptr) int {
	if p.sendHook != nil {
		return p.sendHook(message, wParam, lParam)
	}
	return wapi.SendMessageW(p.hwnd, message, wParam, lParam)
}

func (p *Pane) sendString(message uint32, wParam uintptr, text string) int {
	ptr, _ := windows.BytePtrFromString(text)
	result := p.send(message, wParam, uintptr(unsafe.Pointer(ptr)))
	runtime.KeepAlive(ptr)
	return result
}

// dismissesNativeMenu 列出必须先行关闭主窗口右键菜单的原生子窗口消息。
func dismissesNativeMenu(message uintptr) bool {
	switch message {
	case 0x0007, // WM_SETFOCUS
		0x0201, // WM_LBUTTONDOWN
		0x0204, // WM_RBUTTONDOWN
		0x0207, // WM_MBUTTONDOWN
		0x020A: // WM_MOUSEWHEEL
		return true
	}
	return false
}

func windowProc(hwnd, message, wParam, lParam, id, _ uintptr) uintptr {
	pane := panes[hwnd]
	if pane != nil && checkClipboard != nil && pane.checkClipboardMessage(message, wParam) {
		return 0
	}
	// 原生 Scintilla 子窗口不经过主窗口 WndProc：任何鼠标按下、滚轮或焦点
	// 移入都先关闭主窗口当前右键菜单，再透传给 Scintilla 保持正常落点。
	if pane != nil && pane.nativeDismiss != nil && dismissesNativeMenu(message) {
		pane.nativeDismiss()
	}
	if pane != nil && pane.completion != nil {
		switch message {
		case 0x010D: // WM_IME_STARTCOMPOSITION
			pane.composing = true
			pane.compositionRevision = pane.revision
			pane.completionEvent(CompletionDismiss, "")
		case 0x010E: // WM_IME_ENDCOMPOSITION
			result, _, _ := defSubclass.Call(hwnd, message, wParam, lParam)
			pane.composing = false
			if pane.compositionRevision != pane.revision {
				pane.completionEvent(CompletionTyped, "")
			}
			return result
		case 0x0205: // WM_RBUTTONUP
			if pane.contextMenu != nil {
				pane.openContextMenu(lParam)
				return 0
			}
		case 0x007B: // WM_CONTEXTMENU
			if pane.contextMenu != nil {
				pane.openContextMenu(lParam)
				return 0
			}
		case wmKeyDown:
			pane.ignoreCompletionChar = false
			ctrl := keyDown(vkControl)
			switch {
			case !pane.composing && !ctrl && pane.customCompletion && (wParam == vkUp || wParam == vkDown || wParam == vkPrior || wParam == vkNext):
				if pane.completionNav != nil && pane.completionNav(int(wParam)) {
					return 0
				}
			case !pane.composing && pane.customCompletion && (wParam == vkTab || wParam == vkEnter):
				pane.ignoreCompletionChar = true
				if pane.completionNav != nil && pane.completionNav(5) {
					return 0
				}
			case !pane.composing && pane.customCompletion && wParam == vkEscape:
				pane.customCompletion = false
				pane.ignoreCompletionChar = true
				if pane.completionNav != nil {
					pane.completionNav(6)
				}
				return 0
			case !pane.composing && ctrl && wParam == 0x20: // Ctrl+Space
				pane.ignoreCompletionChar = true
				pane.completionEvent(CompletionManual, "")
				return 0
			case wParam == vkTab && !pane.composing && !ctrl && !keyDown(vkShift) && !keyDown(0x12) &&
				!pane.CompletionActive() && pane.OnTabExpand != nil:
				if pane.OnTabExpand() {
					pane.ignoreCompletionChar = true
					return 0
				}
			case !pane.composing && !ctrl && !keyDown(vkShift) &&
				(wParam == vkTab || wParam == vkEnter) && pane.CompletionActive():
				pane.ignoreCompletionChar = true
				pane.send(sciAutoCComplete, 0, 0)
				return 0
			case !pane.composing && wParam == vkEscape:
				active := pane.CompletionActive()
				pane.completionEvent(CompletionDismiss, "")
				if active {
					pane.HideCompletion()
					pane.ignoreCompletionChar = true
					return 0
				}
			case !pane.composing && (wParam == 0x25 || wParam == 0x27 || wParam == 0x24 || wParam == 0x23):
				// Left, Right, Home and End move the caret away from this list.
				pane.completionEvent(CompletionDismiss, "")
			case wParam == 0x08 || wParam == 0x2E: // Backspace / Delete
				before := pane.revision
				result, _, _ := defSubclass.Call(hwnd, message, wParam, lParam)
				if before != pane.revision && !pane.composing {
					pane.completionEvent(CompletionTyped, "")
				}
				return result
			}
		case wmChar:
			if pane.ignoreCompletionChar {
				pane.ignoreCompletionChar = false
				if wParam == 0 || wParam == 0x20 || wParam == vkTab || wParam == vkEnter || wParam == vkEscape {
					return 0
				}
			}
		case 0x0201: // WM_LBUTTONDOWN, a caret move in the editor
			pane.completionEvent(CompletionDismiss, "")
		}
	}
	switch message {
	case 0x020A: // WM_MOUSEWHEEL：Shift 转换为水平滚动，兼容 Win7
		if keyDown(vkShift) {
			delta := int32(int16(uint16(wParam >> 16)))
			step := int(-delta) * 60 / 120
			if step != 0 {
				x := int(pane.send(sciGetXOffset, 0, 0)) + step
				_, maxX, _ := pane.ScrollHorizontal()
				pane.send(sciSetXOffset, uintptr(max(0, min(x, maxX))), 0)
				pane.notifyScrollChanged()
			}
			return 0
		}
	case wmKeyDown:
		var shortcut Shortcut
		switch {
		case wParam == vkF && keyDown(vkControl) && keyDown(vkShift):
			if pane != nil && pane.composing {
				break
			}
			shortcut = FormatQuery
		case wParam == vkF && keyDown(vkControl):
			shortcut = Find
		case wParam == vkOem2 && keyDown(vkControl):
			shortcut = ToggleComment
		case wParam == vkU && keyDown(vkControl) && keyDown(vkShift):
			shortcut = CycleCase
		case wParam == vkH && keyDown(vkControl):
			shortcut = HistorySearch
		case wParam == vkEscape:
			shortcut = Escape
		case wParam == vkF5:
			shortcut = TestShortcut
		case wParam == vkEnter && keyDown(vkControl):
			shortcut = RunQuery
		case wParam == vkTab && keyDown(vkControl):
			shortcut = NextTab
			if keyDown(vkShift) {
				shortcut = PreviousTab
			}
		}
		if pane := panes[hwnd]; shortcut != 0 && pane != nil {
			if lParam&(1<<30) == 0 && pane.shortcut(shortcut) {
				return 0
			}
			if shortcut != Escape && lParam&(1<<30) != 0 {
				return 0
			}
		}
	case wmChar:
		if (wParam == vkTab || wParam == 6) && keyDown(vkControl) {
			return 0
		}
	case 0x0014: // WM_ERASEBKGND：Scintilla 双缓冲自行完整覆盖，禁止系统刷白底
		return 1
	case wmNCDestroy:
		delete(panes, hwnd)
		removeSubclass.Call(hwnd, subclassCallback, id)
	}
	result, _, _ := defSubclass.Call(hwnd, message, wParam, lParam)
	if pane != nil {
		// Keep syntax styles current immediately after typing/paste, not only
		// when the next paint happens to ask the lexer for styles.
		switch message {
		case wmChar, 0x0300, 0x0302, 0x0303, 0x0304: // WM_CHAR / CUT / PASTE / CLEAR / UNDO
			pane.colouriseAroundCaret()
		}
	}
	if pane != nil && pane.scrollChanged != nil {
		switch message {
		case 0x0005, 0x020A, 0x020E: // WM_SIZE / wheel / horizontal wheel
			pane.notifyScrollChanged()
		}
	}
	return result
}

func keyDown(key uintptr) bool {
	state, _, _ := getKeyState.Call(key)
	return state&0x8000 != 0
}

// ---------- 行号栏与撤销组（v4 SQL 编辑器） ----------

// LineCount 返回编辑器当前行数（含末尾空行）。
func (p *Pane) LineCount() int { return int(p.send(sciGetLineCount, 0, 0)) }

// UndoGroup 把一次文档替换合并为单步撤销。
func (p *Pane) UndoGroup(fn func()) {
	p.send(sciBeginUndoAction, 0, 0)
	defer p.send(sciEndUndoAction, 0, 0)
	fn()
}

func colouriseLines(caret, first, visible, count int, docLine func(int) int) (int, int) {
	start := max(0, min(caret, docLine(first))-2)
	end := min(count-1, max(caret, docLine(first+visible))+4)
	return start, max(start, end)
}

// colouriseAroundCaret refreshes lexer styles for the caret line and the
// current visible window (with small buffer margins) right after typing or
// editing. Small documents still take the simple full-document path.
func (p *Pane) colouriseAroundCaret() {
	const smallDocumentBytes = 16 * 1024
	length := p.send(sciGetTextLength, 0, 0)
	if length <= 0 {
		return
	}
	if length <= smallDocumentBytes {
		p.send(sciColourise, 0, ^uintptr(0))
		return
	}
	lineCount := int(p.send(sciGetLineCount, 0, 0))
	if lineCount <= 0 {
		p.send(sciColourise, 0, ^uintptr(0))
		return
	}
	caret := p.send(sciGetCurrentPos, 0, 0)
	curLine := int(p.send(sciLineFromPosition, uintptr(caret), 0))
	firstVisible := int(p.send(sciGetFirstVisibleLine, 0, 0))
	onScreen := int(p.send(sciLinesOnScreen, 0, 0))
	if onScreen <= 0 {
		onScreen = 24
	}
	// Scintilla reports display lines here. Wrapping and folds change their mapping.
	docLine := func(display int) int {
		line := int(p.send(sciDocLineFromVisible, uintptr(max(0, display)), 0))
		if line < 0 || line >= lineCount {
			return lineCount - 1
		}
		return line
	}
	startLine, endLine := colouriseLines(curLine, firstVisible, onScreen, lineCount, docLine)
	startPos := int(p.send(sciPositionFromLine, uintptr(startLine), 0))
	endPos := int(p.send(sciGetLineEndPosition, uintptr(endLine), 0))
	if endPos < startPos {
		endPos = startPos
	}
	// SCI_COLOURISE end is inclusive; clamp to the document length.
	end := min(int(length), endPos+1)
	if end < startPos {
		end = startPos
	}
	if startPos == 0 && endLine == lineCount-1 {
		p.send(sciColourise, 0, ^uintptr(0))
		return
	}
	p.send(sciColourise, uintptr(startPos), uintptr(end))
}

// ReplaceRange 用 text 替换 [start,end) 并按选区语义保留光标。
func (p *Pane) ReplaceRange(start, end int, text string) {
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	p.SetSelection(start, end)
	p.sendString(sciReplaceSel, 0, text)
	p.send(sciColourise, 0, ^uintptr(0))
}

// UpdateGutterWidth 按当前行数重算行号栏宽度：万行文件不裁切，窄窗保持最小宽度。
func (p *Pane) UpdateGutterWidth() {
	digits := 1
	for n := p.LineCount(); n >= 10; n /= 10 {
		digits++
	}
	if digits < 3 {
		digits = 3
	}
	if digits == p.gutterDigits {
		return
	}
	p.gutterDigits = digits
	dpi := p.gutterDPI
	base := p.sendString(sciTextWidth, styleLineNumber, "999")
	characters := p.sendString(sciTextWidth, styleLineNumber, strings.Repeat("9", digits))
	minWidth := int((48*dpi + 48) / 96)
	p.send(sciSetMarginWidth, 0, uintptr(minWidth+max(0, characters-base)))
}

// EOLMode 与 Encoding 供状态栏读取真实编辑器状态。
func (p *Pane) EOLMode() int  { return int(p.send(sciGetEOLMode, 0, 0)) }
func (p *Pane) Encoding() int { return int(p.send(sciGetCodePage, 0, 0)) }

// MarginWidth 返回行号栏当前宽度（测试与状态栏用）。
func (p *Pane) MarginWidth() int { return int(p.send(sciGetMarginWidth, 0, 0)) }

// Undo 触发一次原生撤销（测试验证单步撤销范围）。
func (p *Pane) Undo()          { p.send(sciUndo, 0, 0) }
func (p *Pane) Redo()          { p.send(2011, 0, 0) }
func (p *Pane) Cut()           { p.send(2177, 0, 0) }
func (p *Pane) Copy()          { p.send(2178, 0, 0) }
func (p *Pane) Paste()         { p.send(2179, 0, 0) }
func (p *Pane) SelectAllText() { p.send(2013, 0, 0) }

func (p *Pane) indentNewLine() {
	caret := int(p.send(sciGetCurrentPos, 0, 0))
	line := p.send(sciLineFromPosition, uintptr(caret), 0)
	if line <= 0 || p.send(sciGetLineEndPosition, uintptr(line), 0) != caret {
		return
	}
	indent := p.send(sciGetLineIndentation, uintptr(line-1), 0)
	if indent > 0 {
		p.send(sciSetLineIndentation, uintptr(line), uintptr(indent))
		p.SetCaret(p.send(sciGetLineIndentPosition, uintptr(line), 0))
	}
}

func (p *Pane) highlightBraces() {
	caret := p.send(sciGetCurrentPos, 0, 0)
	if p.braceCache && caret == p.braceCaret && p.revision == p.braceRevision {
		return
	}
	p.braceCaret, p.braceRevision, p.braceCache = caret, p.revision, true
	for _, pos := range []int{caret - 1, caret} {
		if pos < 0 || p.send(sciGetStyleAt, uintptr(pos), 0) != 10 { // SCE_SQL_OPERATOR
			continue
		}
		switch p.send(sciGetCharAt, uintptr(pos), 0) {
		case '(', ')', '[', ']':
			match := p.send(sciBraceMatch, uintptr(pos), 0)
			if match >= 0 {
				p.send(sciBraceHighlight, uintptr(pos), uintptr(match))
			} else {
				p.send(sciBraceBadLight, uintptr(pos), 0)
			}
			return
		}
	}
	p.send(sciBraceHighlight, ^uintptr(0), ^uintptr(0))
}

// Dark 报告最近一次 ApplyTheme 使用的主题（浅/深），用于主题切换回归。
func (p *Pane) Dark() bool { return p.dark }

// Bounds 返回编辑器子窗口当前客户区矩形（父窗口坐标）。
func (p *Pane) Bounds() wapi.RECT { return p.bounds }

// BeginCustomCompletion 进入自定义候选词弹窗模式：方向键/Tab/Enter/Esc 交由 nav 处理。
func (p *Pane) BeginCustomCompletion(nav func(kind int) bool) {
	p.customCompletion = true
	p.completionNav = nav
}

// EndCustomCompletion 退出自定义候选词模式。
func (p *Pane) EndCustomCompletion() {
	p.customCompletion = false
	p.completionNav = nil
}

// PointXFromPosition 返回字符位置在客户区的 X 坐标（SCI_POINTXFROMPOSITION）。
func (p *Pane) PointXFromPosition(pos int) int32 {
	return int32(p.send(sciPointXFromPosition, 0, uintptr(pos)))
}

// PointYFromPosition 返回字符位置在客户区的 Y 坐标（SCI_POINTYFROMPOSITION）。
func (p *Pane) PointYFromPosition(pos int) int32 {
	return int32(p.send(sciPointYFromPosition, 0, uintptr(pos)))
}

// LineHeight 返回当前字体行高（物理像素）。
func (p *Pane) LineHeight() int32 {
	return int32(p.send(sciTextHeight, 0, 0))
}

// LineHeightAtPosition 返回指定字符所在行的实际像素行高。
func (p *Pane) LineHeightAtPosition(pos int) int32 {
	line := p.send(sciLineFromPosition, uintptr(pos), 0)
	return int32(p.send(sciTextHeightForLine, uintptr(line), 0))
}

// ScreenRect 返回编辑器窗口的屏幕矩形（物理像素）。
func (p *Pane) ScreenRect() wapi.RECT {
	var r wapi.RECT
	wapi.GetWindowRect(p.hwnd, &r)
	return r
}

// ScreenPointFromPosition 把字符位置转换为屏幕坐标。
func (p *Pane) ScreenPointFromPosition(pos int) (int32, int32) {
	x, y := p.PointXFromPosition(pos), p.PointYFromPosition(pos)
	pt := wapi.POINT{X: x, Y: y}
	wapi.ClientToScreen(p.hwnd, &pt)
	return pt.X, pt.Y
}

// SetContextMenuHandler 注册自绘右键菜单回调。
func (p *Pane) SetContextMenuHandler(fn func(x, y int32, inSelection bool)) { p.contextMenu = fn }

// SetNativeDismiss 注册原生子窗口输入/焦点变化时的关闭回调。Scintilla 是
// 独立 Win32 子窗口，点击不会经过主窗口回调，必须由子类化路径主动通知。
func (p *Pane) SetNativeDismiss(fn func()) { p.nativeDismiss = fn }

// CanUndo / CanRedo 暴露 Scintilla 的撤销状态。
func (p *Pane) CanUndo() bool { return p.send(2174, 0, 0) != 0 }
func (p *Pane) CanRedo() bool { return p.send(2173, 0, 0) != 0 }

// openContextMenu 保护选区并把点击位置交给外部菜单。
func (p *Pane) openContextMenu(lParam uintptr) {
	if p.contextMenu == nil {
		return
	}
	pt := wapi.POINT{X: int32(int16(lParam & 0xFFFF)), Y: int32(int16((lParam >> 16) & 0xFFFF))}
	if lParam == ^uintptr(0) || lParam == 0xFFFFFFFF {
		// WM_CONTEXTMENU 键盘触发：使用光标位置。
		pt = wapi.POINT{X: p.PointXFromPosition(int(p.send(sciGetCurrentPos, 0, 0))), Y: p.PointYFromPosition(int(p.send(sciGetCurrentPos, 0, 0)))}
	}
	pos := int(p.send(2022 /*SCI_POSITIONFROMPOINT*/, uintptr(pt.X), uintptr(pt.Y)))
	if pos < 0 {
		pos = int(p.send(sciGetCurrentPos, 0, 0))
	}
	start, end := p.Selection()
	inSel := start != end && pos >= start && pos <= end
	if !inSel {
		p.SetSelection(pos, pos)
	}
	p.contextMenu(pt.X, pt.Y, inSel)
}
