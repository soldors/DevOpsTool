package main

// crisp_lines_windows.go · 1px 直线/边框的整数像素对齐绘制。
// 这些线全部走 GDI 实心矩形，不经过 GDI+ 抗锯齿，因此天然保持单像素。

import (
	"math"

	"github.com/twgh/xcgui/wapi"
)

func crisp(v int32) int32 { return int32(math.Round(float64(v))) }

func drawCrispHLine(p nativePainter, dc uintptr, x, y, width int32, color uint32) {
	if width <= 0 {
		return
	}
	x, y = crisp(x), crisp(y)
	p.fillRect(dc, wapi.RECT{Left: x, Top: y, Right: x + crisp(width), Bottom: y + 1}, color)
}

func drawCrispVLine(p nativePainter, dc uintptr, x, y, height int32, color uint32) {
	if height <= 0 {
		return
	}
	x, y = crisp(x), crisp(y)
	p.fillRect(dc, wapi.RECT{Left: x, Top: y, Right: x + 1, Bottom: y + crisp(height)}, color)
}

func drawCrispRectBorder(p nativePainter, dc uintptr, r wapi.RECT, color uint32) {
	l, t, rr, b := crisp(r.Left), crisp(r.Top), crisp(r.Right), crisp(r.Bottom)
	if rr <= l || b <= t {
		return
	}
	p.fillRect(dc, wapi.RECT{Left: l, Top: t, Right: rr, Bottom: t + 1}, color)
	p.fillRect(dc, wapi.RECT{Left: l, Top: b - 1, Right: rr, Bottom: b}, color)
	p.fillRect(dc, wapi.RECT{Left: l, Top: t + 1, Right: l + 1, Bottom: b - 1}, color)
	p.fillRect(dc, wapi.RECT{Left: rr - 1, Top: t + 1, Right: rr, Bottom: b - 1}, color)
}
