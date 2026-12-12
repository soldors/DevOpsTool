package main

// chrome_border_windows.go · 主窗口 1px 外边框与原生 DWM 阴影（v4）。
//
// 规范：
//   - 非最大化时在客户区最外圈绘制 1 物理像素边框，不随 DPI 加粗；
//   - 浅色：聚焦 #C5CBD6 / 失焦 #E2E8F0；深色：聚焦 #3B4252 / 失焦 #2B303B；
//   - 最大化隐藏边框并取消 1px 内缩；
//   - 通过 DwmExtendFrameIntoClientArea(1px) 启用原生阴影，DWM 不可用时静默降级。

import (
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

// 外边框颜色（0xRRGGBB）。
const (
	borderLightActive   = themeFrameLight
	borderLightInactive = themeSlate200
	borderDarkActive    = themeFrameDark
	borderDarkInactive  = themeFrameDarkInactive
)

// outerInset 返回为非最大化窗口保留的边框内缩（物理像素）。
func (d *nativeWindow) outerInset() int32 {
	if d.maximized {
		return 0
	}
	return 1
}

// outerBorderColor 按主题与激活态返回边框颜色。
func (d *nativeWindow) outerBorderColor() uint32 {
	dark := d.app != nil && d.app.theme.dark
	active := d.active
	switch {
	case dark && active:
		return borderDarkActive
	case dark:
		return borderDarkInactive
	case active:
		return borderLightActive
	default:
		return borderLightInactive
	}
}

// paintOuterBorder 在客户区最外圈绘制 1 物理像素边框（四边各 1px，互不重叠角落）。
func (d *nativeWindow) paintOuterBorder(dc uintptr, rect wapi.RECT) {
	one := d.outerInset()
	if dc == 0 || one == 0 || rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return
	}
	color := d.outerBorderColor()
	// 用 fillRect 保证 1 物理像素，不经 px() 缩放。
	d.painter.fillRect(dc, wapi.RECT{Left: rect.Left, Top: rect.Top, Right: rect.Right, Bottom: rect.Top + one}, color)
	d.painter.fillRect(dc, wapi.RECT{Left: rect.Left, Top: rect.Bottom - one, Right: rect.Right, Bottom: rect.Bottom}, color)
	d.painter.fillRect(dc, wapi.RECT{Left: rect.Left, Top: rect.Top + one, Right: rect.Left + one, Bottom: rect.Bottom - one}, color)
	d.painter.fillRect(dc, wapi.RECT{Left: rect.Right - one, Top: rect.Top + one, Right: rect.Right, Bottom: rect.Bottom - one}, color)
}

// ---------- DWM 原生阴影 ----------

var (
	dwmapi                       = windows.NewLazySystemDLL("dwmapi.dll")
	dwmExtendFrameIntoClientArea = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
	dwmIsCompositionEnabled      = dwmapi.NewProc("DwmIsCompositionEnabled")
)

const wmDWMCompositionChanged = 0x031e

// dwmMargins 对应 MARGINS 结构。
type dwmMargins struct {
	Left, Right, Top, Bottom int32
}

func dwmCompositionEnabled() bool {
	if dwmIsCompositionEnabled.Find() != nil {
		return false
	}
	var enabled int32
	status, _, _ := dwmIsCompositionEnabled.Call(uintptr(unsafe.Pointer(&enabled)))
	return status == 0 && enabled != 0
}

// updateWindowShadow re-enables non-client rendering for the main window and
// extends the compositor frame by the width of the painted border.
func (d *nativeWindow) updateWindowShadow() bool {
	if d.hwnd == 0 || !dwmCompositionEnabled() || dwmExtendFrameIntoClientArea.Find() != nil ||
		!setDWMNonClientRendering(d.hwnd, true) {
		return false
	}
	inset := d.outerInset()
	margins := dwmMargins{Left: inset, Right: inset, Top: inset, Bottom: inset}
	if status, _, _ := dwmExtendFrameIntoClientArea.Call(d.hwnd, uintptr(unsafe.Pointer(&margins))); status != 0 {
		setDWMNonClientRendering(d.hwnd, false)
		return false
	}
	return true
}

// setActive 更新激活态并按需重绘外边框颜色。
func (d *nativeWindow) setActive(active bool) {
	if d.active == active {
		return
	}
	d.active = active
	if d.hwnd != 0 {
		invalidate(d.hwnd)
	}
}
