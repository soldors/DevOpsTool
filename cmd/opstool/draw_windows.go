package main

// D02 · GDI 绘图helpers：矩形填充、圆角、边框、文本、图标几何图元。
//
// 所有坐标均为物理像素（调用方已用 px() 换算）。颜色参数为 0xRRGGBB。

import (
	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
)

var (
	gdiPolygon           = gdi32.NewProc("Polygon")
	gdiPolyline          = gdi32.NewProc("Polyline")
	gdiCreatePen         = gdi32.NewProc("CreatePen")
	gdiCreateSolidBr     = gdi32.NewProc("CreateSolidBrush")
	gdiSetBkColor        = gdi32.NewProc("SetBkColor")
	gdiSaveDC            = gdi32.NewProc("SaveDC")
	gdiRestoreDC         = gdi32.NewProc("RestoreDC")
	gdiIntersectClipRect = gdi32.NewProc("IntersectClipRect")
	gdiExtSelectClipRgn  = gdi32.NewProc("ExtSelectClipRgn")
)

// fillRect 用当前 DC_BRUSH 填充颜色。
func (p nativePainter) fillRect(dc uintptr, rect wapi.RECT, color uint32) {
	p.fill(dc, rect, color)
}

// roundRect 画圆角矩形（逻辑 radius 已为物理像素）。
func (p nativePainter) roundRect(dc uintptr, rect wapi.RECT, radius int32, color uint32) {
	FillAARoundedRect(dc, rect, radius, color)
}

// roundFrame 画圆角边框（不填充内部）。
func (p nativePainter) roundFrame(dc uintptr, rect wapi.RECT, radius int32, color uint32, width int32) {
	StrokeAARoundedRect(dc, rect, radius, color, width)
}

// hLine / vLine 画 1 物理像素分隔线。
func (p nativePainter) hLine(dc uintptr, x, y, width int32, color uint32) {
	p.fillRect(dc, wapi.RECT{Left: x, Top: y, Right: x + width, Bottom: y + 1}, color)
}
func (p nativePainter) vLine(dc uintptr, x, y, height int32, color uint32) {
	p.fillRect(dc, wapi.RECT{Left: x, Top: y, Right: x + 1, Bottom: y + height}, color)
}

// dot 画实心圆点（状态指示）。
func (p nativePainter) dot(dc uintptr, cx, cy, r int32, color uint32) {
	FillAACircle(dc, cx, cy, r, color)
}

// poly 用点集填充多边形（用于三角等图标）。points 为物理像素坐标对。
func (p nativePainter) poly(dc uintptr, color uint32, points []wapi.POINT) {
	aaFillPolygon(dc, points, color)
}

// putText 是绘制单行文本的便捷入口（带垂直居中与省略）。
func (p nativePainter) putText(dc uintptr, rect wapi.RECT, font uintptr, color uint32, s string, flags uintptr) {
	drawNativeText(dc, rect, font, color, s, flags)
}

// textLeft 左对齐单行。
func (p nativePainter) textLeft(dc uintptr, rect wapi.RECT, font uintptr, color uint32, s string) {
	p.putText(dc, rect, font, color, s, 0)
}

// textCenter 居中单行。
func (p nativePainter) textCenter(dc uintptr, rect wapi.RECT, font uintptr, color uint32, s string) {
	p.putText(dc, rect, font, color, s, dtCenter)
}

// textRight 右对齐单行。
func (p nativePainter) textRight(dc uintptr, rect wapi.RECT, font uintptr, color uint32, s string) {
	p.putText(dc, rect, font, color, s, dtRight)
}

// textWrapped 多行折行（不省略），从 rect 顶部开始。
func (p nativePainter) textWrapped(dc uintptr, rect wapi.RECT, font uintptr, color uint32, s string) {
	nativeFont(font).DrawWrapped(dc, gfx.Rect(rect), gfx.Color(color), s)
}

func wrappedTextHeight(dc uintptr, font uintptr, text string, width int32) int32 {
	if dc == 0 {
		return 0
	}
	return nativeFont(font).WrappedHeight(dc, text, width)
}

func textSize(dc uintptr, font uintptr, s string) (int32, int32) {
	// OpsTool 的无 DC 布局探测只计算固定边距。屏幕度量由调用方显式使用 gfx.Font.MeasureText。
	if dc == 0 {
		return 0, 0
	}
	return nativeFont(font).MeasureText(dc, s)
}

func textExtentChunk(dc uintptr, font uintptr, s string) (int32, int32) {
	if dc == 0 {
		return 0, 0
	}
	return (gfx.Font{Primary: font}).MeasureText(dc, s)
}

// procGetDC / procReleaseDC helpers for offscreen measurement.
func acquireDC(hwnd uintptr) uintptr {
	dc, _, _ := procGetDC.Call(hwnd)
	return dc
}

func freeDC(hwnd, dc uintptr) { procReleaseDC.Call(hwnd, dc) }
