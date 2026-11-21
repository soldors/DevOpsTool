package main

// 通用小工具：矩形构造、控件移动、自检结果结构。

import (
	"time"

	"github.com/twgh/xcgui/wapi"
)

type probeResult struct {
	delivered int
	elapsed   time.Duration
	complete  bool
}

func box(x, y, width, height int32) wapi.RECT {
	return wapi.RECT{Left: x, Top: y, Right: x + width, Bottom: y + height}
}

// inset 收缩矩形。
func inset(r wapi.RECT, dx, dy int32) wapi.RECT {
	return wapi.RECT{Left: r.Left + dx, Top: r.Top + dy, Right: r.Right - dx, Bottom: r.Bottom - dy}
}

func moveControl(hwnd uintptr, rect wapi.RECT) {
	wapi.MoveWindow(hwnd, rect.Left, rect.Top, rect.Right-rect.Left, rect.Bottom-rect.Top, true)
}

// gDPI 是进程当前 DPI，供无窗口上下文的绘制助手换算逻辑像素使用。
var gDPI int32 = 96

// px 将逻辑像素换算为物理像素（单次换算，round(逻辑×DPI/96)）。
func px(value int32) int32 {
	return (value*gDPI + 48) / 96
}
