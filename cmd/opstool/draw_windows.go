package main

// D02 · GDI 绘图helpers：矩形填充、圆角、边框、文本、图标几何图元。
//
// 所有坐标均为物理像素（调用方已用 px() 换算）。颜色参数为 0xRRGGBB。

import (
	"runtime"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

var (
	gdiRoundRect         = gdi32.NewProc("RoundRect")
	gdiPolygon           = gdi32.NewProc("Polygon")
	gdiPolyline          = gdi32.NewProc("Polyline")
	gdiEllipse           = gdi32.NewProc("Ellipse")
	gdiCreatePen         = gdi32.NewProc("CreatePen")
	gdiCreateSolidBr     = gdi32.NewProc("CreateSolidBrush")
	gdiGetTextExtent     = gdi32.NewProc("GetTextExtentPoint32W")
	gdiSetBkColor        = gdi32.NewProc("SetBkColor")
	gdiSaveDC            = gdi32.NewProc("SaveDC")
	gdiRestoreDC         = gdi32.NewProc("RestoreDC")
	gdiIntersectClipRect = gdi32.NewProc("IntersectClipRect")
)

// fillRect 用当前 DC_BRUSH 填充颜色。
func (p nativePainter) fillRect(dc uintptr, rect wapi.RECT, color uint32) {
	p.fill(dc, rect, color)
}

// roundRect 画圆角矩形（逻辑 radius 已为物理像素）。
func (p nativePainter) roundRect(dc uintptr, rect wapi.RECT, radius int32, color uint32) {
	prev, _, _ := selectObject.Call(dc, p.brush)
	setBrushColor.Call(dc, colorRef(color))
	// RoundRect 用 DC_PEN 画边；这里选空对象避免描边，靠 fill 覆盖。
	penPrev, _, _ := selectObject.Call(dc, p.pen)
	setPenColor.Call(dc, colorRef(color))
	gdiRoundRect.Call(dc, uintptr(rect.Left), uintptr(rect.Top), uintptr(rect.Right),
		uintptr(rect.Bottom), uintptr(radius*2), uintptr(radius*2))
	selectObject.Call(dc, penPrev)
	selectObject.Call(dc, prev)
}

// roundFrame 画圆角边框（不填充内部）。
func (p nativePainter) roundFrame(dc uintptr, rect wapi.RECT, radius int32, color uint32, width int32) {
	pen, _, _ := gdiCreatePen.Call(0 /*PS_SOLID*/, uintptr(width), colorRef(color))
	prev, _, _ := selectObject.Call(dc, pen)
	brush, _, _ := getStockObject.Call(5) // NULL_BRUSH / HOLLOW_BRUSH
	brushPrev, _, _ := selectObject.Call(dc, brush)
	gdiRoundRect.Call(dc, uintptr(rect.Left), uintptr(rect.Top), uintptr(rect.Right),
		uintptr(rect.Bottom), uintptr(radius*2), uintptr(radius*2))
	selectObject.Call(dc, brushPrev)
	selectObject.Call(dc, prev)
	if pen != 0 {
		deleteObject.Call(pen)
	}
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
	prev, _, _ := selectObject.Call(dc, p.brush)
	penPrev, _, _ := selectObject.Call(dc, p.pen)
	setBrushColor.Call(dc, colorRef(color))
	setPenColor.Call(dc, colorRef(color))
	gdiEllipse.Call(dc, uintptr(cx-r), uintptr(cy-r), uintptr(cx+r+1), uintptr(cy+r+1))
	selectObject.Call(dc, penPrev)
	selectObject.Call(dc, prev)
}

// poly 用点集填充多边形（用于三角等图标）。points 为物理像素坐标对。
func (p nativePainter) poly(dc uintptr, color uint32, points []wapi.POINT) {
	if len(points) < 3 {
		return
	}
	prev, _, _ := selectObject.Call(dc, p.brush)
	penPrev, _, _ := selectObject.Call(dc, p.pen)
	setBrushColor.Call(dc, colorRef(color))
	setPenColor.Call(dc, colorRef(color))
	gdiPolygon.Call(dc, uintptr(unsafe.Pointer(&points[0])), uintptr(len(points)))
	selectObject.Call(dc, penPrev)
	selectObject.Call(dc, prev)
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
	chars, err := windows.UTF16FromString(s)
	if err != nil || len(chars) <= 1 {
		return
	}
	previous, _, _ := selectObject.Call(dc, font)
	setBkMode.Call(dc, 1)
	setTextColor.Call(dc, colorRef(color))
	drawClientText.Call(dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1),
		uintptr(unsafe.Pointer(&rect)), dtNoPrefix|dtWordBreak)
	if previous != 0 {
		selectObject.Call(dc, previous)
	}
	runtime.KeepAlive(chars)
}

// wrappedTextHeight 用 DrawTextW DT_CALCRECT 测量折行高度。
func wrappedTextHeight(dc uintptr, font uintptr, text string, width int32) int32 {
	chars, err := windows.UTF16FromString(text)
	if err != nil || len(chars) <= 1 || width <= 0 {
		return 0
	}
	prev, _, _ := selectObject.Call(dc, font)
	rect := wapi.RECT{Right: width}
	drawClientText.Call(dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1),
		uintptr(unsafe.Pointer(&rect)), dtNoPrefix|dtWordBreak|0x0400) // DT_CALCRECT
	if prev != 0 {
		selectObject.Call(dc, prev)
	}
	runtime.KeepAlive(chars)
	return rect.Bottom - rect.Top
}

// textSize 计算文本像素宽高，用于图标按钮命中/布局。
func textSize(dc uintptr, font uintptr, s string) (int32, int32) {
	chars, err := windows.UTF16FromString(s)
	if err != nil || len(chars) <= 1 {
		return 0, 0
	}
	prev, _, _ := selectObject.Call(dc, font)
	var size struct{ cx, cy int32 }
	gdiGetTextExtent.Call(dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1),
		uintptr(unsafe.Pointer(&size)))
	if prev != 0 {
		selectObject.Call(dc, prev)
	}
	runtime.KeepAlive(chars)
	return size.cx, size.cy
}

// getDC / releaseDC helpers for offscreen measurement.
func acquireDC(hwnd uintptr) uintptr {
	dc, _, _ := getDC.Call(hwnd)
	return dc
}

func freeDC(hwnd, dc uintptr) { releaseDC.Call(hwnd, dc) }
