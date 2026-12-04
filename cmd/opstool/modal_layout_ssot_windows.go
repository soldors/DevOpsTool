package main

// modal_layout_ssot_windows.go · 滚动模态弹窗的"布局真源 → 原子重排 → 视口精裁"公共设施。
//
// 背景（联审缺陷）：带滚动条的 ModalDialogFrame 弹窗曾出现原生 EDIT 子窗口与
// GDI+ 自绘外壳坐标失步（端口值漂到上一行外壳里、白底 EDIT 压住上方分段按钮、
// 拖动滚动条时白块穿模）。根因是"绘制"与"EDIT 定位"各自手算 Y 坐标，且
// scrollY 在钳位前/后混用。这里提供唯一入口：
//
//  1. flatSingleLineRect：仅以 shellRect 为基准计算 EDIT 矩形（绝不叠加 scrollY）；
//  2. deferRelayoutEdits：BeginDeferWindowPos/DeferWindowPos/EndDeferWindowPos
//     一次性原子更新全部 EDIT（SWP_NOZORDER|SWP_NOACTIVATE），随后 RedrawWindow；
//  3. clipEditToViewport：完全可见清除裁剪区；部分越界用 SetWindowRgn 精裁，
//     严格遵守 SetWindowRgn 所有权（成功交系统释放、失败立即 DeleteObject）。

import (
	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
)

var (
	beginDeferWindowPos = user32.NewProc("BeginDeferWindowPos")
	deferWindowPos      = user32.NewProc("DeferWindowPos")
	endDeferWindowPos   = user32.NewProc("EndDeferWindowPos")
	createRectRgn       = gdi32.NewProc("CreateRectRgn")
	setWindowRgn        = user32.NewProc("SetWindowRgn")
	redrawWindowNative  = user32.NewProc("RedrawWindow")
)

const (
	swpNoZOrder   = uintptr(0x0004)
	swpHideWindow = uintptr(0x0080)

	rdwInvalidate  = uintptr(0x0001)
	rdwErase       = uintptr(0x0004)
	rdwUpdateNow   = uintptr(0x0100)
	rdwAllChildren = uintptr(0x0080)

	// wsClipChildren 父窗裁剪子窗：避免白色 EDIT 越过圆角/边框绘制。
	wsClipChildren = uintptr(0x02000000)
)

// flatSingleLineRect 只按外壳矩形计算单行 EDIT 的最终矩形（无任何 scroll/header 偏移）。
// 与 layoutFlatSingleLineEdit 的区别：本函数不移动窗口，便于在原子批量更新中复用。
func (d *nativeWindow) flatSingleLineRect(shell wapi.RECT, kind flatEditKind, trailingIcon int32) wapi.RECT {
	shellH := shell.Bottom - shell.Top
	shellW := shell.Right - shell.Left
	if shellH <= 0 || shellW <= 0 {
		return wapi.RECT{}
	}
	tm := d.fontLineHeight(d.flatEditFont(kind))
	if tm <= 0 {
		tm = d.px(16)
	}
	editH := tm + d.px(2)
	if maxH := shellH - d.px(4); editH > maxH {
		editH = maxH
	}
	if editH < 1 {
		editH = 1
	}
	editY := shell.Top + (shellH-editH)/2
	editX := shell.Left + d.px(10)
	editW := shellW - d.px(20) - trailingIcon
	if editW < d.px(10) {
		editW = max(d.px(10), shellW-d.px(20))
	}
	return wapi.RECT{Left: editX, Top: editY, Right: editX + editW, Bottom: editY + editH}
}

// editPlacement 是一次原子重排中单个 EDIT 的目标状态。
type editPlacement struct {
	hwnd    uintptr
	rect    wapi.RECT // 全尺寸 EDIT 矩形（未裁剪）
	visible bool
}

// deferRelayoutEdits 原子更新一组 EDIT 的位置与显隐，然后同步重绘父窗。
//   - 位置/显隐通过 DeferWindowPos 批量提交（SWP_NOZORDER|SWP_NOACTIVATE）；
//   - 提交后对每个可见 EDIT 按视口做精裁（完全可见清区，部分越界设 HRGN）。
func (d *nativeWindow) deferRelayoutEdits(view wapi.RECT, places []editPlacement, repaintParent uintptr) {
	if len(places) == 0 {
		if repaintParent != 0 {
			redrawWindowNative.Call(repaintParent, 0, 0, 0, rdwInvalidate|rdwUpdateNow)
		}
		return
	}
	hdwp, _, _ := beginDeferWindowPos.Call(uintptr(len(places)))
	deferred := false
	for _, p := range places {
		if p.hwnd == 0 {
			continue
		}
		if hdwp == 0 {
			// BeginDeferWindowPos 失败：退化为直接 SetWindowPos（仍然一次性重绘）。
			if p.visible {
				moveWindow.Call(p.hwnd, uintptr(p.rect.Left), uintptr(p.rect.Top),
					uintptr(p.rect.Right-p.rect.Left), uintptr(p.rect.Bottom-p.rect.Top), 1)
			} else {
				showWindowNative.Call(p.hwnd, 0)
			}
			continue
		}
		if !p.visible {
			next, _, _ := deferWindowPos.Call(hdwp, p.hwnd, 0, 0, 0, 0, 0,
				swpNoZOrder|swpNoActivate|swpHideWindow)
			if next != 0 {
				hdwp = next
			}
			continue
		}
		next, _, _ := deferWindowPos.Call(hdwp, p.hwnd, 0,
			uintptr(p.rect.Left), uintptr(p.rect.Top),
			uintptr(p.rect.Right-p.rect.Left), uintptr(p.rect.Bottom-p.rect.Top),
			swpNoZOrder|swpNoActivate|swpShowWindow)
		if next == 0 {
			moveWindow.Call(p.hwnd, uintptr(p.rect.Left), uintptr(p.rect.Top),
				uintptr(p.rect.Right-p.rect.Left), uintptr(p.rect.Bottom-p.rect.Top), 1)
			continue
		}
		hdwp = next
		deferred = true
	}
	if deferred && hdwp != 0 {
		endDeferWindowPos.Call(hdwp)
	}
	// 位置提交后按视口精裁（跨边界时不再靠"压缩高度"制造假象）。
	for _, p := range places {
		if p.hwnd == 0 || !p.visible {
			continue
		}
		d.clipEditToViewport(p.hwnd, p.rect, view)
	}
	if repaintParent != 0 {
		redrawWindowNative.Call(repaintParent, 0, 0, 0,
			rdwInvalidate|rdwUpdateNow|rdwErase)
	}
}

// clipEditToViewport 让 EDIT 的有效可见区严格落在 view 内：
//   - 完全在视口内：清除窗口区域（SetWindowRgn(hwnd, 0, false)）；
//   - 与视口无交集：返回 false（调用方应 SW_HIDE）；
//   - 部分相交：把交集换算为 EDIT 局部坐标后 SetWindowRgn 精裁。
//
// SetWindowRgn 所有权规则：成功后 HRGN 归系统，调用方不得再 DeleteObject；
// 失败（返回 0）说明系统未接管，必须立即 DeleteObject 防 GDI 泄漏。
func (d *nativeWindow) clipEditToViewport(edit uintptr, inner, view wapi.RECT) bool {
	if edit == 0 {
		return false
	}
	inter := intersectRect(inner, view)
	if inter.Right <= inter.Left || inter.Bottom <= inter.Top {
		showWindowNative.Call(edit, 0)
		return false
	}
	if inter == inner {
		// 完全可见：清除任何历史裁剪区。
		setWindowRgn.Call(edit, 0, 0)
		return true
	}
	hrgn, _, _ := createRectRgn.Call(
		uintptr(inter.Left-inner.Left), uintptr(inter.Top-inner.Top),
		uintptr(inter.Right-inner.Left), uintptr(inter.Bottom-inner.Top))
	if hrgn == 0 {
		showWindowNative.Call(edit, 0)
		return false
	}
	if ok, _, _ := setWindowRgn.Call(edit, hrgn, 1); ok == 0 {
		// 系统未接管 → 由我们释放，并隐藏以杜绝穿模。
		deleteObject.Call(hrgn)
		showWindowNative.Call(edit, 0)
		return false
	}
	return true
}

// intersectRect 返回两个矩形的交集（无交集时返回空矩形）。
func intersectRect(a, b wapi.RECT) wapi.RECT {
	return wapi.RECT{
		Left:   max32(a.Left, b.Left),
		Top:    max32(a.Top, b.Top),
		Right:  min32(a.Right, b.Right),
		Bottom: min32(a.Bottom, b.Bottom),
	}
}

// rectIntersectionArea 返回两个矩形的交集面积（供单测断言"零重叠"）。
func rectIntersectionArea(a, b wapi.RECT) int64 {
	r := intersectRect(a, b)
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return 0
	}
	return int64(r.Right-r.Left) * int64(r.Bottom-r.Top)
}

// modalWindowStyle 返回模态卡片窗口样式：POPUP|VISIBLE|CLIPCHILDREN。
// WS_CLIPCHILDREN 保证父窗绘制不会覆盖原生 EDIT，同时 EDIT 越界时也不会
// 在父窗上留下残影。
func modalWindowStyle() xcc.WS_ { return xcc.WS_(0x80000000|0x04000000) | xcc.WS_(wsClipChildren) }
