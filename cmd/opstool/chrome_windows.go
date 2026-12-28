package main

// GDI 绘制基础设施：Win32 消息常量、DC 获取、画笔/字体/文本/线条原语、
// 自绘标题栏与命中测试、DWM 装饰与弹窗。

import (
	"runtime"
	"strings"

	"github.com/soldors/winui/gfx"
	"opstool/internal/core"
	"unicode"
	"unicode/utf16"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"
)

const (
	wmNCCalcSize      = 0x0083
	wmNCHitTest       = 0x0084
	wmNCPaint         = 0x0085
	wmNCActivate      = 0x0086
	wmNCLButtonDblClk = 0x00A3
	wmGetMinMaxInfo   = 0x0024
	wmEraseBackground = 0x0014
	wmDrawItem        = 0x002b
	wmClose           = 0x0010
	windowStyle       = -16
	windowExStyle     = -20

	dtCenter      = 0x0001
	dtRight       = 0x0002
	dtVCenter     = 0x0004
	dtSingleLine  = 0x0020
	dtNoPrefix    = 0x0800
	dtEndEllipsis = 0x8000
	dtWordBreak   = 0x0010

	hitClient  = 1
	hitCaption = 2
)

var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	setProcessDPIAware     = user32.NewProc("SetProcessDPIAware")
	setProcessDpiAwareCtx  = user32.NewProc("SetProcessDpiAwarenessContext")
	getDpiForWindow        = user32.NewProc("GetDpiForWindow")
	shcore                 = windows.NewLazySystemDLL("shcore.dll")
	setProcessDpiAwareness = shcore.NewProc("SetProcessDpiAwareness")
	getDeviceCaps          = windows.NewLazySystemDLL("gdi32.dll").NewProc("GetDeviceCaps")
	fillClientRect         = user32.NewProc("FillRect")
	frameClientRect        = user32.NewProc("FrameRect")
	drawClientText         = user32.NewProc("DrawTextW")
	getUpdateRect          = user32.NewProc("GetUpdateRect")
	gdi32                  = windows.NewLazySystemDLL("gdi32.dll")
	getStockObject         = gdi32.NewProc("GetStockObject")
	createFont             = gdi32.NewProc("CreateFontW")
	setBrushColor          = gdi32.NewProc("SetDCBrushColor")
	setPenColor            = gdi32.NewProc("SetDCPenColor")
	setBkMode              = gdi32.NewProc("SetBkMode")
	setTextColor           = gdi32.NewProc("SetTextColor")
	moveTo                 = gdi32.NewProc("MoveToEx")
	lineTo                 = gdi32.NewProc("LineTo")
	getTextFace            = gdi32.NewProc("GetTextFaceW")
	dwmSetWindowAttr       = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
)

// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 is ((DPI_AWARENESS_CONTEXT)-4).
const dpiAwarenessContextPerMonitorV2 = ^uintptr(3)

// enableProcessDPIAwareness upgrades the process to Per-Monitor DPI v2 when
// available, falling back to Per-Monitor v1 (Win8.1) and finally system DPI
// awareness (Win7 SP1). All newer-entry exports are resolved lazily so the
// binary never fails to start on older Windows.
func enableProcessDPIAwareness() {
	if setProcessDpiAwareCtx.Find() == nil {
		if ok, _, _ := setProcessDpiAwareCtx.Call(dpiAwarenessContextPerMonitorV2); ok != 0 {
			return
		}
	}
	if setProcessDpiAwareness.Find() == nil {
		if hr, _, _ := setProcessDpiAwareness.Call(2); hr == 0 {
			return
		}
	}
	setProcessDPIAware.Call()
}

// windowDPI returns the effective DPI for hwnd, using GetDpiForWindow on
// Windows 10 1607+ and falling back to the system DPI on older releases.
func windowDPI(hwnd uintptr) int32 {
	if hwnd != 0 && getDpiForWindow.Find() == nil {
		if dpi, _, _ := getDpiForWindow.Call(hwnd); dpi != 0 {
			return int32(dpi)
		}
	}
	return systemDPI()
}

type paintStruct struct {
	dc      uintptr
	erase   int32
	paint   wapi.RECT
	restore int32
	update  int32
	reserve [32]byte
}

type minMaxInfo struct {
	reserved, maxSize, maxPosition, minTrackSize, maxTrackSize wapi.POINT
}

func colorRef(rgb uint32) uintptr {
	return uintptr(gfx.Color(rgb).ColorRef())
}

// ---- 字体工厂（按字体栈回退） ----

// GDI lfQuality values mapped from the user's FontRendering preference.
const (
	fontQualitySoft     byte = 4 // ANTIALIASED_QUALITY (grayscale)
	fontQualitySharp    byte = 5 // CLEARTYPE_QUALITY (grid-fit)
	fontQualityStandard byte = 6 // CLEARTYPE_NATURAL_QUALITY (natural advances)
	defaultFontQuality       = fontQualityStandard
)

// fontRenderingQuality maps the persisted FontRenderingMode to a Win32
// lfQuality byte. Unknown values normalize to the natural ClearType mode.
func fontRenderingQuality(mode FontRenderingMode) byte {
	switch mode {
	case FontRenderingSoft:
		return fontQualitySoft
	case FontRenderingSharp:
		return fontQualitySharp
	case FontRenderingStandard:
		return fontQualityStandard
	}
	return fontQualityStandard
}

func normalizeFontQuality(quality byte) byte {
	switch quality {
	case fontQualitySoft, fontQualitySharp, fontQualityStandard:
		return quality
	default:
		return defaultFontQuality
	}
}

func makeSpecFont(spec fontSpec, dpi int32) uintptr {
	return makeStackFont(fontStackUI, spec, dpi, "ui")
}
func makeMonoFont(spec fontSpec, dpi int32) uintptr {
	return makeStackFont(fontStackMono, spec, dpi, "mono")
}

// makeStackFont 按字体栈挑选实际安装的族并创建字体，记录请求 vs 实际字体。
func makeStackFont(stack []string, spec fontSpec, dpi int32, role string) uintptr {
	return makeStackFontQuality(stack, spec, dpi, role, defaultFontQuality)
}

func makeStackFontQuality(stack []string, spec fontSpec, dpi int32, role string, quality byte) uintptr {
	chosen := pickAvailable(stack)
	font := makeFaceFontQuality(chosen, spec.size, spec.weight, dpi, quality)
	recordFont(role, stack[0], actualFaceName(font))
	return font
}

// actualFaceName 读回已创建字体实际映射到的字体名（SelectObject 后 GetTextFaceW）。
func actualFaceName(hfont uintptr) string {
	if hfont == 0 {
		return ""
	}
	dc, _, _ := procGetDC.Call(0)
	if dc == 0 {
		return ""
	}
	defer procReleaseDC.Call(0, dc)
	prev, _, _ := procSelectObject.Call(dc, hfont)
	var buf [64]uint16
	n, _, _ := getTextFace.Call(dc, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if prev != 0 {
		procSelectObject.Call(dc, prev)
	}
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

func makeFaceFont(face string, size, weight, dpi int32) uintptr {
	return makeFaceFontQuality(face, size, weight, dpi, defaultFontQuality)
}

func makeFaceFontQuality(face string, size, weight, dpi int32, quality byte) uintptr {
	ptr, _ := windows.UTF16PtrFromString(face)
	height := -(size*dpi + 48) / 96
	font, _, _ := createFont.Call(uintptr(height), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0,
		uintptr(normalizeFontQuality(quality)), 0, uintptr(unsafe.Pointer(ptr)))
	runtime.KeepAlive(ptr)
	return font
}

func makeStackFontTenthsQuality(stack []string, sizeTenths, weight, dpi int32, role string, quality byte) uintptr {
	chosen := pickAvailable(stack)
	font := makeFaceFontTenthsQuality(chosen, sizeTenths, weight, dpi, quality)
	recordFont(role, stack[0], actualFaceName(font))
	return font
}

func makeFaceFontTenthsQuality(face string, sizeTenths, weight, dpi int32, quality byte) uintptr {
	ptr, _ := windows.UTF16PtrFromString(face)
	height := -((sizeTenths*dpi + 480) / 960)
	font, _, _ := createFont.Call(uintptr(height), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0,
		uintptr(normalizeFontQuality(quality)), 0, uintptr(unsafe.Pointer(ptr)))
	runtime.KeepAlive(ptr)
	return font
}

func (p nativePainter) fill(dc uintptr, rect wapi.RECT, color uint32) {
	setBrushColor.Call(dc, colorRef(color))
	fillClientRect.Call(dc, uintptr(unsafe.Pointer(&rect)), p.brush)
}

func (p nativePainter) frame(dc uintptr, rect wapi.RECT, color uint32) {
	setBrushColor.Call(dc, colorRef(color))
	frameClientRect.Call(dc, uintptr(unsafe.Pointer(&rect)), p.brush)
}

func drawNativeText(dc uintptr, rect wapi.RECT, font uintptr, color uint32, text string, flags uintptr) {
	if fb := monoCJKFallback(font); fb != 0 && containsCJK(text) {
		drawNativeTextCJK(dc, rect, font, fb, color, text, flags)
		return
	}
	chars, err := windows.UTF16FromString(text)
	if err != nil || len(chars) <= 1 {
		return
	}
	previous, _, _ := procSelectObject.Call(dc, font)
	setBkMode.Call(dc, 1) // TRANSPARENT
	setTextColor.Call(dc, colorRef(color))
	drawClientText.Call(dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1), uintptr(unsafe.Pointer(&rect)),
		dtSingleLine|dtVCenter|dtNoPrefix|dtEndEllipsis|flags)
	if previous != 0 {
		procSelectObject.Call(dc, previous)
	}
}

// drawNativeTextCJK draws mixed Latin/CJK text by selecting the matching
// monospaced or UI fallback HFONT per homogeneous rune run.  Widths use the
// same rune ownership as textSize, keeping caret/selection coordinates exact.
func drawNativeTextCJK(dc uintptr, rect wapi.RECT, font, fb uintptr, color uint32, text string, flags uintptr) {
	avail := rect.Right - rect.Left
	if avail <= 0 {
		return
	}
	prev, _, _ := procSelectObject.Call(dc, font)
	setBkMode.Call(dc, 1)
	setTextColor.Call(dc, colorRef(color))
	totalW, _ := textSize(dc, font, text)
	x := rect.Left
	if flags&dtRight != 0 && totalW < avail {
		x = rect.Right - totalW
	} else if flags&dtCenter != 0 && totalW < avail {
		x = rect.Left + (avail-totalW)/2
	}
	drawSeg := func(seg string, f uintptr, at int32, w int32) {
		chars, err := windows.UTF16FromString(seg)
		if err != nil || len(chars) <= 1 {
			return
		}
		if at >= rect.Right {
			return
		}
		right := min(rect.Right, at+max(1, w))
		if right <= at {
			return
		}
		procSelectObject.Call(dc, f)
		r := wapi.RECT{Left: at, Top: rect.Top, Right: right, Bottom: rect.Bottom}
		drawClientText.Call(dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1),
			uintptr(unsafe.Pointer(&r)), dtSingleLine|dtVCenter|dtNoPrefix)
		runtime.KeepAlive(chars)
	}
	if totalW <= avail {
		forEachCJKRun(text, func(seg string, cjk bool) bool {
			f := font
			if cjk {
				f = fb
			}
			w, _ := textSize(dc, f, seg)
			drawSeg(seg, f, x, w)
			x += w
			return true
		})
	} else {
		ellW := textWidth(dc, fb, "…")
		budget := avail - ellW
		if budget < 0 {
			budget = 0
		}
		used := int32(0)
		drawnEllipsis := false
		forEachCJKRun(text, func(seg string, cjk bool) bool {
			f := font
			if cjk {
				f = fb
			}
			segW, _ := textSize(dc, f, seg)
			if used+segW <= budget {
				drawSeg(seg, f, x+used, segW)
				used += segW
				return true
			}
			remain := budget - used
			if remain < 0 {
				remain = 0
			}
			prefix, pw := truncateTextToWidth(dc, f, seg, remain)
			if prefix != "" {
				drawSeg(prefix, f, x+used, pw)
				used += pw
			}
			drawSeg("…", fb, x+used, ellW)
			drawnEllipsis = true
			return false
		})
		if !drawnEllipsis {
			drawSeg("…", fb, x+used, ellW)
		}
	}
	if prev != 0 {
		procSelectObject.Call(dc, prev)
	}
}

func truncateTextToWidth(dc uintptr, font uintptr, s string, maxW int32) (string, int32) {
	runes := []rune(s)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		w, _ := textSize(dc, font, string(runes[:mid]))
		if w <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if lo == 0 {
		return "", 0
	}
	out := string(runes[:lo])
	w, _ := textSize(dc, font, out)
	return out, w
}

func (p nativePainter) stroke(dc uintptr, fromX, fromY, toX, toY int32, color uint32) {
	switch {
	case fromY == toY:
		left := min(fromX, toX)
		p.hLine(dc, left, fromY, max(fromX, toX)-left+1, color)
	case fromX == toX:
		top := min(fromY, toY)
		p.vLine(dc, fromX, top, max(fromY, toY)-top+1, color)
	default:
		DrawAALine(dc, fromX, fromY, toX, toY, color, 1)
	}
}

// paintWindow builds the frame in a memory DC, then copies the dirty pixels.
func (d *nativeWindow) paintWindow(hwnd uintptr, popup bool) {
	var paint paintStruct
	dc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
	if dc == 0 {
		return
	}
	var rect wapi.RECT
	if !popup {
		// 先登记补刷 defer、后登记 EndPaint defer：LIFO 保证 procEndPaint.Call 先执行，
		// 随后的 invalidateRegion 不会被 EndPaint 清除。
		defer func() { d.presentTooltipDamage(hwnd, rect, paint.paint) }()
	}
	defer func() { procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint))) }()
	if !wapi.GetClientRect(hwnd, &rect) || rect.Right <= rect.Left || rect.Bottom <= rect.Top ||
		paint.paint.Right <= paint.paint.Left || paint.paint.Bottom <= paint.paint.Top {
		return
	}
	buffer, hover := &d.windowBuffer, &d.windowHover
	if popup {
		buffer, hover = &d.popupBuffer, &d.popupHover
	}
	d.paintHover = hover
	defer func() { d.paintHover = nil }()
	gridOnly := !popup && d.gridPaintPending && buffer.dc != 0 && rect == d.layout.client &&
		paint.paint == d.gridPaint.body
	if buffer.prepare(dc, rect.Right-rect.Left, rect.Bottom-rect.Top) {
		if !gridOnly || !d.paintScrolledGrid(buffer.dc) {
			d.paintFrame(buffer.dc, rect, popup)
		}
		if buffer.present(dc, paint.paint) {
			d.paintCount++
			d.bufferedHits++
			return
		}
		buffer.release()
	}
	d.paintCount++
	d.paintFrame(dc, rect, popup)
}

func (d *nativeWindow) paintFrame(dc uintptr, rect wapi.RECT, popup bool) {
	d.paintHover.regions = d.paintHover.regions[:0]
	if popup {
		d.popupHits.reset()
		if d.popupKind == "conn" {
			d.paintConnDialog(dc, rect)
		} else {
			d.paintPopup(dc, rect)
		}
		return
	}
	d.frameTipRect = wapi.RECT{}
	d.tipPopupWanted = false
	d.tooltipFrameShown = false
	target := d.focusTargetForPaint()
	d.paintFocusAction = target
	d.hits.reset()
	d.gridPaint = resultGridPaint{}
	d.objectSearch.field, d.objectSearch.caret = wapi.RECT{}, wapi.RECT{}
	d.uiaSQL = uiaSQLRegions{}
	c := d.painter.col()
	// 单次 DPI 换算后的布局。
	l := d.computeLayout(rect)
	d.layout = l

	d.painter.fill(dc, rect, c.Rail)
	d.paintTopBar(dc, l)
	if d.app.module == moduleSQL {
		d.paintSQL(dc, l)
	} else {
		d.paintModule(dc, l)
	}
	d.paintStatusBar(dc, l)
	if l.inspectorOn && d.app.module == moduleAssets {
		d.paintAssetInspector(dc, l.inspector)
	}
	d.paintGlobalIconTooltip(dc, rect)
	d.paintToast(dc, l)
	if d.tipPopupHwnd != 0 && !d.tipPopupWanted {
		d.hideTooltipPopup()
	}
	d.restorePaintedFocus(target)
	d.paintFocusAction = action{}
	d.clampFocusIndex()
	d.paintObjectSearchCaret(dc)
	if d.keyboardFocus {
		d.paintFocusRing(dc)
	}
	d.paintOuterBorder(dc, rect)
	if d.gridPaint.snapshot == nil {
		d.gridLayout = resultGridLayout{}
	}
}

// paintFocusRing 在当前键盘焦点区域绘制 2 逻辑像素 Accent 边框（D25/D48）。
func (d *nativeWindow) paintFocusRing(dc uintptr) {
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok || r.rect.Right <= r.rect.Left {
		return
	}
	c := d.painter.col()
	if r.action.kind == "sql-obj-search" && r.rect == d.objectSearch.field {
		aaStrokeRoundRect(dc, d.painter, r.rect, d.px(7), c.Accent, d.px(2))
		return
	}
	rect := inset(r.rect, -d.px(1), -d.px(1))
	d.painter.roundFrame(dc, rect, d.px(radiusControl), c.Accent, d.px(2))
}

func invalidate(hwnd uintptr) {
	invalidateRegion(hwnd, nil)
}

func invalidateRegion(hwnd uintptr, rect *wapi.RECT) {
	if hwnd != 0 {
		procInvalidateRect.Call(hwnd, uintptr(unsafe.Pointer(rect)), 0)
	}
}

func monitorInfo(hwnd uintptr) wapi.MONITORINFO {
	var info wapi.MONITORINFO
	monitor := wapi.MonitorFromWindow(hwnd, wapi.MONITOR_DEFAULTTONEAREST)
	if !wapi.GetMonitorInfo(monitor, &info) {
		info.RcMonitor = wapi.RECT{Right: wapi.GetSystemMetrics(wapi.SM_CXSCREEN), Bottom: wapi.GetSystemMetrics(wapi.SM_CYSCREEN)}
		info.RcWork = info.RcMonitor
	}
	return info
}

func (d *nativeWindow) setWindowLimits(hwnd uintptr, limits *minMaxInfo) {
	if limits == nil {
		return
	}
	info := monitorInfo(hwnd)
	work := info.RcWork
	limits.maxPosition = wapi.POINT{X: work.Left - info.RcMonitor.Left, Y: work.Top - info.RcMonitor.Top}
	limits.maxSize = wapi.POINT{X: work.Right - work.Left, Y: work.Bottom - work.Top}
	limits.minTrackSize = wapi.POINT{X: min(d.px(760), limits.maxSize.X), Y: min(d.px(520), limits.maxSize.Y)}
}

func (d *nativeWindow) hitTest(hwnd, lParam uintptr) uintptr {
	var rect wapi.RECT
	origin := wapi.POINT{}
	if !wapi.GetClientRect(hwnd, &rect) || !wapi.ClientToScreen(hwnd, &origin) {
		return hitClient
	}
	return d.hitTestClient(rect, msgX(lParam)-origin.X, msgY(lParam)-origin.Y)
}

func (d *nativeWindow) hitTestClient(rect wapi.RECT, x, y int32) uintptr {
	const (
		left       = 10
		right      = 11
		top        = 12
		topLeft    = 13
		topRight   = 14
		bottom     = 15
		bottomLeft = 16
		bottomR    = 17
	)
	if !inside(rect, x, y) {
		return hitClient
	}
	bar := rect
	bar.Bottom = min(bar.Bottom, bar.Top+d.px(topBarHeight))
	_, _, captions := d.topBarControls(bar)
	// 关闭/最大化/最小化三键整体优先于右上角缩放热区：clientW-1,0 必须
	// 命中关闭按钮，不允许落成 HTTOPRIGHT 斜向缩放光标。
	for _, button := range captions {
		if inside(button, x, y) {
			return hitClient
		}
	}
	if d.gridDragBar != nil {
		return hitClient
	}
	if d.app != nil {
		if s := d.app.currentSession(); s.resultPaneExpanded() && s.result != nil && s.view.resultTab == 0 &&
			d.gridScrollbarArea(s, x, y) {
			return hitClient
		}
	}
	if !d.maximized {
		if zoomed, _, _ := isZoomed.Call(d.hwnd); d.hwnd != 0 && zoomed != 0 {
			return hitClient
		}
		border := d.px(4)
		l, r, t, b := x < rect.Left+border, x >= rect.Right-border, y < rect.Top+border, y >= rect.Bottom-border
		switch {
		case t && l:
			return topLeft
		case t && r:
			return topRight
		case b && l:
			return bottomLeft
		case b && r:
			return bottomR
		case t:
			return top
		case b:
			return bottom
		case l:
			return left
		case r:
			return right
		}
	}

	bar = rect
	bar.Bottom = min(bar.Bottom, bar.Top+d.px(topBarHeight))
	if !inside(bar, x, y) {
		return hitClient
	}
	theme, settings, _ := d.topBarControls(bar)
	toggleSize := d.px(28)
	toggle := box(settings.Right+d.px(6), bar.Top+(bar.Bottom-bar.Top-toggleSize)/2, toggleSize, toggleSize)
	if inside(theme, x, y) || inside(settings, x, y) || inside(toggle, x, y) {
		return hitClient
	}
	for _, tab := range d.topBarModules(bar, theme.Left) {
		if inside(tab, x, y) {
			return hitClient
		}
	}
	return hitCaption
}

func (d *nativeWindow) toggleMaximized() {
	show := xcc.SW_SHOWMAXIMIZED
	if d.windowZoomed() {
		show = xcc.SW_RESTORE
	}
	wapi.ShowWindow(d.hwnd, show)
}

var isZoomed = user32.NewProc("IsZoomed")

// windowZoomed 实时读取窗口最大化状态；测试/无 HWND 夹具回退到布局标志。
func (d *nativeWindow) windowZoomed() bool {
	if d == nil {
		return false
	}
	if d.hwnd != 0 {
		if zoomed, _, _ := isZoomed.Call(d.hwnd); zoomed != 0 {
			return true
		}
		return false
	}
	return d.maximized
}

func messagePointer[T any](value uintptr) *T {
	return *(**T)(unsafe.Pointer(&value))
}

func applyDWMDecoration(hwnd uintptr) {
	if dwmSetWindowAttr.Find() != nil {
		return
	}
	setDWMNonClientRendering(hwnd, false)
	corner, border := uint32(1), uint32(0xfffffffe)
	dwmSetWindowAttr.Call(hwnd, 33, uintptr(unsafe.Pointer(&corner)), 4)
	dwmSetWindowAttr.Call(hwnd, 34, uintptr(unsafe.Pointer(&border)), 4)
}

func setDWMNonClientRendering(hwnd uintptr, enabled bool) bool {
	if dwmSetWindowAttr.Find() != nil {
		return false
	}
	const dwmwaNCRenderingPolicy = 2
	policy := uint32(1) // DWMNCRP_DISABLED
	if enabled {
		policy = 2 // DWMNCRP_ENABLED
	}
	status, _, _ := dwmSetWindowAttr.Call(hwnd, dwmwaNCRenderingPolicy, uintptr(unsafe.Pointer(&policy)), unsafe.Sizeof(policy))
	return status == 0
}

// ---- 弹窗（D12 连接弹窗、SSH 主机密钥确认等复用）----

func (d *nativeWindow) closePopup() {
	popup := d.popup
	if popup == 0 {
		return
	}
	d.cancelLiveConnTest()
	d.stopConnCaretBlink()
	procEnableWindow.Call(d.hwnd, 1)
	wapi.DestroyWindow(popup)
	d.popupBuffer.release()
	d.popupHover = hoverState{}
	d.popupHits.reset()
	d.popup = 0
	d.popupKind = ""
	d.conn = nil
	d.popupFocus = 0
	wapi.SetForegroundWindow(d.hwnd)
	d.restoreFocus()
}

func (d *nativeWindow) popupProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case wapi.WM_PAINT:
		d.paintWindow(hwnd, true)
		return 0
	case wmEraseBackground:
		return 1
	case wapi.WM_MOUSEMOVE:
		x, y := msgX(lParam), msgY(lParam)
		d.popupHover.move(hwnd, x, y)
		if cd := d.conn; cd != nil && cd.driverOpen {
			idx := connDriverAt(d, connDriverListRect(d, popupRect(hwnd)), x, y)
			if idx != cd.driverHover {
				cd.driverHover = idx
				invalidate(hwnd)
			}
		}
		return 0
	case wmMouseLeave:
		d.popupHover.leave(hwnd)
		return 0
	case wapi.WM_LBUTTONUP:
		x, y := msgX(lParam), msgY(lParam)
		if cd := d.conn; cd != nil && cd.driverOpen {
			list := connDriverListRect(d, popupRect(hwnd))
			if idx := connDriverAt(d, list, x, y); idx >= 0 {
				d.dispatchPopup(act("conn-driver-pick", connDriverOptions[idx].Label, idx))
			} else {
				cd.driverOpen, cd.driverHover = false, -1
				invalidate(hwnd)
			}
			return 0
		}
		if r, ok := d.popupHits.at(x, y); ok {
			if r.action.kind == "conn-field" || r.action.kind == "conn-driver" {
				changed := d.popupFocus != r.action.n
				d.popupFocus = r.action.n
				if changed && d.conn != nil {
					d.conn.caret, d.conn.caretStart, d.conn.caretHigh = 0, 0, 0
				}
				if r.action.kind == "conn-field" {
					d.setConnCaretFromClick(hwnd, r.rect, x)
				}
			}
			d.dispatchPopup(r.action)
		}
		return 0
	case wapi.WM_KEYDOWN:
		if cd := d.conn; cd != nil && cd.driverOpen {
			switch wParam {
			case vkEscape:
				cd.driverOpen, cd.driverHover = false, -1
				invalidate(hwnd)
				return 0
			case 0x26, 0x28: // Up, Down
				current := cd.driverHover
				if current < 0 {
					current = max(0, connDriverIndexOf(cd.driver))
				}
				step := -1
				if wParam == 0x28 {
					step = 1
				}
				cd.driverHover = (current + step + len(connDriverOptions)) % len(connDriverOptions)
				invalidate(hwnd)
				return 0
			case vkReturn:
				if cd.driverHover >= 0 && cd.driverHover < len(connDriverOptions) {
					d.dispatchPopup(act("conn-driver-pick", connDriverOptions[cd.driverHover].Label, cd.driverHover))
				} else {
					cd.driverOpen, cd.driverHover = false, -1
					invalidate(hwnd)
				}
				return 0
			case vkTabKey:
				cd.driverOpen, cd.driverHover = false, -1
			default:
				return 0
			}
		}
		switch wParam {
		case vkEscape:
			d.closePopup()
			return 0
		case vkTabKey:
			if d.popupKind == "conn" {
				n := d.popupHits.focusCount()
				if n > 0 {
					if shiftDown() {
						d.popupFocus = (d.popupFocus - 1 + n) % n
					} else {
						d.popupFocus = (d.popupFocus + 1) % n
					}
					d.resetConnCaret()
					invalidate(hwnd)
				}
				return 0
			}
		case vkReturn:
			if d.popupKind == "conn" {
				if d.activateConnDriver() {
					return 0
				}
				if target, ok := d.popupHits.focusRect(d.popupFocus); ok && target.action.kind != "conn-field" {
					d.dispatchPopup(target.action)
				} else {
					d.dispatchPopup(act("conn-save", "", 0))
				}
			} else {
				d.closePopup()
			}
			return 0
		}
		if d.popupKind == "conn" && d.connInputKey(wParam) {
			return 0
		}
	case wapi.WM_CHAR:
		if d.popupKind == "conn" {
			d.connTypeChar(wParam)
			return 0
		}
	case wapi.WM_TIMER:
		if d.conn != nil && d.popupKind == "conn" && wParam == connCaretTimerID {
			d.conn.caretVisible = !d.conn.caretVisible
			invalidate(hwnd)
			return 0
		}
	case wapi.WM_SETFOCUS:
		if d.popupKind == "conn" {
			d.startConnCaretBlink()
			invalidate(hwnd)
		}
	case wapi.WM_KILLFOCUS:
		d.stopConnCaretBlink()
		if d.conn != nil {
			d.conn.caretHigh = 0
		}
		invalidate(hwnd)
	case wmClose:
		d.closePopup()
		return 0
	}
	return wapi.DefWindowProc(hwnd, message, wParam, lParam)
}

// dispatchPopup 处理弹窗内的动作。
func (d *nativeWindow) dispatchPopup(a action) {
	cd := d.conn
	switch a.kind {
	case "popup-ok", "popup-cancel":
		d.closePopup()
		return
	case "conn-tls":
		if cd != nil && cd.live && !cd.envProd && !cd.saving {
			d.cancelLiveConnTest()
			switch cd.tlsMode {
			case "disable":
				cd.tlsMode = "prefer"
			case "prefer":
				cd.tlsMode = "require"
			case "require":
				cd.tlsMode = "verify-full"
			default:
				cd.tlsMode = "disable"
			}
		}
	case "conn-readonly":
		if cd != nil && !cd.readOnlyLocked {
			cd.readOnly = !cd.readOnly
		}
	case "conn-field":
		d.popupFocus = a.n
	case "conn-driver":
		if cd != nil && cd.live && !cd.saving {
			d.cancelLiveConnTest()
			d.popupFocus = a.n
			cd.driverOpen = !cd.driverOpen
			if cd.driverOpen {
				cd.driverHover = connDriverIndexOf(cd.driver)
			}
		}
	case "conn-driver-pick":
		if cd != nil && cd.live && !cd.saving {
			d.cancelLiveConnTest()
			connSelectDriver(cd, a.a)
			cd.driverOpen, cd.driverHover = false, -1
			d.resetConnCaret()
			d.connRebuildForDriverChange()
		}
	case "conn-oracle-mode":
		if cd != nil && !cd.saving {
			d.cancelLiveConnTest()
			if strings.EqualFold(cd.oracleMode, "sid") {
				cd.oracleMode = "service_name"
			} else {
				cd.oracleMode = "sid"
			}
			cd.tested = ""
		}
	case "conn-oracle-role":
		if cd != nil && !cd.saving {
			d.cancelLiveConnTest()
			switch strings.ToLower(cd.oracleRole) {
			case "normal", "":
				cd.oracleRole = "sysdba"
			case "sysdba":
				cd.oracleRole = "sysoper"
			default:
				cd.oracleRole = "normal"
			}
			cd.tested = ""
		}
	case "conn-test":
		if cd != nil && cd.live {
			d.testLiveConnection(cd)
			break
		}
		if cd != nil {
			if cd.host == "" {
				cd.tested = "连接失败：主机为空"
			} else if containsFold(cd.host, "bad") {
				cd.tested = "连接失败：无法解析主机地址（可重试）"
			} else {
				cd.tested = "连接成功 · 12 ms · 只读权限已确认"
			}
		}
	case "conn-save":
		if cd != nil && cd.live {
			d.saveLiveConnection(cd)
			break
		}
		if cd != nil {
			if problem := connDialogValidate(cd); problem != "" {
				cd.tested = problem
				break
			}
			env := envTest
			if cd.envProd {
				env = envProd
			}
			d.app.assets = append(d.app.assets, asset{
				id: core.NewID("asset"), name: cd.name, env: env, driver: cd.driver,
				host: cd.host, port: cd.port, db: cd.db, kind: moduleSQL, readOnly: cd.readOnly,
				oracleMode: cd.oracleMode, oracleRole: cd.oracleRole,
			})
			d.setToast("已保存连接 " + cd.name)
			d.closePopup()
			return
		}
	}
	if d.popup != 0 {
		invalidate(d.popup)
	}
}

func (d *nativeWindow) activateConnDriver() bool {
	if d.conn == nil || !d.conn.live {
		return false
	}
	fields := connFields(d.conn)
	if d.popupFocus < 0 || d.popupFocus >= len(fields) || fields[d.popupFocus].key != "driver" {
		return false
	}
	d.dispatchPopup(act("conn-driver", "", d.popupFocus))
	return true
}

func (d *nativeWindow) connInputKey(key uintptr) bool {
	cd := d.conn
	if cd == nil || cd.saving {
		return false
	}
	fields := connFields(cd)
	if d.popupFocus < 0 || d.popupFocus >= len(fields) {
		return false
	}
	field := fields[d.popupFocus].key
	if cd.live && field == "driver" {
		if key == 0x20 || key == 0x26 || key == 0x28 {
			return d.activateConnDriver()
		}
		return false
	}
	if field == "oracleMode" || field == "oracleRole" {
		return false
	}
	value := cd.getField(field)
	switch key {
	case 0x25: // Left
		cd.caret = connCaretClamp(value, cd.caret-1)
	case 0x27: // Right
		cd.caret = connCaretClamp(value, cd.caret+1)
	case 0x24: // Home
		cd.caret = 0
	case 0x23: // End
		cd.caret = len([]rune(value))
	case 0x2e: // Delete is a key message rather than a text character.
		d.cancelLiveConnTest()
		text, caret := connDeleteAt(value, cd.caret)
		cd.setField(field, text)
		cd.caret = caret
	default:
		return false
	}
	cd.caretHigh = 0
	d.startConnCaretBlink()
	if d.popup != 0 {
		invalidate(d.popup)
	}
	return true
}

// connTypeChar 把 WM_CHAR 输入写入当前聚焦字段。
func (d *nativeWindow) connTypeChar(wParam uintptr) {
	cd := d.conn
	if cd == nil {
		return
	}
	if cd.saving || cd.driverOpen {
		return
	}
	fields := connFields(cd)
	if d.popupFocus < 0 || d.popupFocus >= len(fields) {
		return
	}
	key := fields[d.popupFocus].key
	if cd.live && key == "driver" {
		return // 驱动只能通过下拉选择。
	}
	if key == "oracleMode" || key == "oracleRole" {
		return
	}
	if wParam == 8 { // backspace
		cd.caretHigh = 0
		d.cancelLiveConnTest()
		text, caret := connBackspace(cd.getField(key), cd.caret)
		cd.setField(key, text)
		cd.caret = caret
	} else {
		ch := rune(wParam)
		if ch >= 0xd800 && ch <= 0xdbff {
			cd.caretHigh = uint16(ch)
			return
		}
		if ch >= 0xdc00 && ch <= 0xdfff {
			ch = utf16.DecodeRune(rune(cd.caretHigh), ch)
		}
		cd.caretHigh = 0
		if !unicode.IsPrint(ch) || ch == unicode.ReplacementChar {
			return
		}
		d.cancelLiveConnTest()
		text, caret := connInsertRune(cd.getField(key), cd.caret, ch)
		cd.setField(key, text)
		cd.caret = caret
	}
	d.startConnCaretBlink()
	if d.popup != 0 {
		invalidate(d.popup)
	}
}

func trimLastRune(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return string(r[:len(r)-1])
}

func (d *nativeWindow) paintPopup(dc uintptr, rect wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fill(dc, rect, c.Panel)
	p.roundFrame(dc, wapi.RECT{Left: 0, Top: 0, Right: rect.Right - 1, Bottom: rect.Bottom - 1}, px(radiusPanel), c.Border, 1)
	p.textLeft(dc, box(px(20), px(14), rect.Right-px(40), px(28)), p.panelTitle, c.Text, "工作台说明")
	p.textLeft(dc, box(px(20), px(56), rect.Right-px(40), px(24)), p.body, c.Text, "当前工作台包含 SQL、API、SSH、追踪、审计与资产模块。")
	p.textLeft(dc, box(px(20), px(84), rect.Right-px(40), px(24)), p.body, c.Muted, "按 Esc 或回车关闭本弹窗。")
	ok := box(rect.Right-px(104), rect.Bottom-px(48), px(84), px(30))
	p.roundRect(dc, ok, px(radiusControl), c.Primary)
	p.textCenter(dc, ok, p.bodyStrong, c.PrimaryText, "确定")
	d.popupHits.add(ok, act("popup-ok", "", 0), "确定")
}

func (d *nativeWindow) restoreFocus() {
	// 弹窗关闭后：SQL 模块回到当前会话编辑器，其他模块回到主窗，
	// 并清除键盘焦点环，避免焦点悬空（D25 / UI-03）。
	if d.app.module == moduleSQL {
		if pane, ok := d.panes[d.sessionID()]; ok {
			pane.Focus()
			return
		}
	}
	wapi.SetFocus(d.hwnd)
}

// clampFocusIndex 修复焦点链缩短后的索引，保留 -1 表示没有控件焦点。
func (d *nativeWindow) clampFocusIndex() {
	d.focusIndex = max(-1, min(d.focusIndex, d.hits.focusCount()-1))
}
