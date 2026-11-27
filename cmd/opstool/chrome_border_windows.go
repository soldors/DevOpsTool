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
	borderLightActive   = 0xC5CBD6
	borderLightInactive = 0xE2E8F0
	borderDarkActive    = 0x3B4252
	borderDarkInactive  = 0x2B303B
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
	if dc == 0 || d.maximized || rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return
	}
	color := d.outerBorderColor()
	one := int32(1)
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
	dwmSetWindowAttributeShadow  = dwmapi.NewProc("DwmSetWindowAttribute")
)

// dwmMargins 对应 MARGINS 结构。
type dwmMargins struct {
	Left, Right, Top, Bottom int32
}

// enableDWMShadow 通过 1px margin 让 DWM 为主窗口生成原生投影。
// 失败（Win7 无合成 / 调用不可用）时静默返回，由 1px 外框保底。
func enableDWMShadow(hwnd uintptr) {
	if hwnd == 0 || dwmIsCompositionEnabled.Find() != nil || dwmExtendFrameIntoClientArea.Find() != nil {
		return
	}
	var enabled int32
	if ok, _, _ := dwmIsCompositionEnabled.Call(uintptr(unsafe.Pointer(&enabled))); ok != 0 || enabled == 0 {
		return
	}
	margins := dwmMargins{Left: 1, Right: 1, Top: 1, Bottom: 1}
	dwmExtendFrameIntoClientArea.Call(hwnd, uintptr(unsafe.Pointer(&margins)))
	// DWMWA_NCRENDERING_ENABLED(1) 保持默认；显式确保非客户区渲染开启以复用系统阴影。
	if dwmSetWindowAttributeShadow.Find() == nil {
		enabled = 1
		dwmSetWindowAttributeShadow.Call(hwnd, 1, uintptr(unsafe.Pointer(&enabled)), 4)
	}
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
