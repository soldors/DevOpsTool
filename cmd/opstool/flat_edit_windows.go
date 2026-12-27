package main

// flat_edit_windows.go · 全仓原生 EDIT 公共收口：统一字体绑定 + 单行精准垂直居中。
//
// 背景：各弹窗此前各自 CreateWindowEx("EDIT") 且未发送 WM_SETFONT，导致输入框
// 退回 Win32 默认字体（与 UI 字体脱节），且文字紧贴左上角、上下不居中。
// 从此所有单行表单输入框统一走 createFlatEdit + layoutFlatSingleLineEdit；
// 多行 SQL/代码输入走 createFlatMultilineEdit + layoutFlatMultiLineEdit。

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
)

// flatEditKind 决定 EDIT 绑定的字体族。
type flatEditKind int

const (
	flatEditUI   flatEditKind = iota // 单行表单输入：与标签/按钮一致的 UI 字体
	flatEditCode                     // 多行 SQL/代码：等宽字体
)

// Win32 消息号。
const (
	wmSetFont               = 0x0030
	wmGetFont               = 0x0031
	editMultiline   xcc.WS_ = 0x0004
	editPassword    xcc.WS_ = 0x0020
	editAutoHScroll xcc.WS_ = 0x0080
	editWantReturn  xcc.WS_ = 0x1000
)

type flatEditState struct {
	kind            flatEditKind
	owner           *nativeWindow
	cue             string
	password        bool
	passwordVisible bool
	multiline       bool
}

var flatEdits sync.Map
var flatEditCallback = syscall.NewCallback(flatEditProc)

// flatEditFont 返回该类型 EDIT 应绑定的字体句柄（与自绘标签/按钮同源）。
func (d *nativeWindow) flatEditFont(kind flatEditKind) uintptr {
	if d == nil {
		return 0
	}
	if kind == flatEditCode {
		return d.painter.code
	}
	return d.painter.body
}

// applyFlatEditFont 立即为 EDIT 绑定统一字体（TRUE = 立即重绘）。
func (d *nativeWindow) applyFlatEditFont(edit uintptr, kind flatEditKind) {
	if edit == 0 {
		return
	}
	if font := d.flatEditFont(kind); font != 0 {
		wapi.SendMessageW(edit, wmSetFont, font, 1)
	}
}

// flatEditBoundFont 返回 EDIT 当前绑定的字体句柄（供单测断言）。
func flatEditBoundFont(edit uintptr) uintptr {
	if edit == 0 {
		return 0
	}
	return uintptr(wapi.SendMessageW(edit, wmGetFont, 0, 0))
}

// fontLineHeight 用 GetDC + SelectObject + GetTextMetricsW 取真实字高，用完成对释放。
func (d *nativeWindow) fontLineHeight(font uintptr) int32 {
	if font == 0 {
		return 0
	}
	dc, _, _ := procGetDC.Call(0)
	if dc == 0 {
		return 0
	}
	defer procReleaseDC.Call(0, dc)
	h, _ := v4TextMetrics(dc, font)
	return h
}

// createFlatEdit 创建带统一字体的原生 EDIT。
// style 只传 EDIT 自身风格位（WS_CHILD/WS_VISIBLE 与 ES_* 由调用方或此函数补齐）。
func (d *nativeWindow) createFlatEdit(parent uintptr, style xcc.WS_, kind flatEditKind) uintptr {
	return d.createFlatEditID(parent, style, kind, 0)
}

// createFlatEditID 额外指定控件 id（父窗用 WM_COMMAND/EN_CHANGE 路由时必需）。
func (d *nativeWindow) createFlatEditID(parent uintptr, style xcc.WS_, kind flatEditKind, id uintptr) uintptr {
	return d.createFlatEditControl(parent, style&^(editMultiline|editWantReturn), kind, id)
}

func (d *nativeWindow) createFlatMultilineEdit(parent uintptr, style xcc.WS_, kind flatEditKind) uintptr {
	return d.createFlatEditControl(parent, style|editMultiline|editWantReturn, kind, 0)
}

func (d *nativeWindow) createFlatEditControl(parent uintptr, style xcc.WS_, kind flatEditKind, id uintptr) uintptr {
	if parent == 0 {
		return 0
	}
	module := wapi.GetModuleHandleW("")
	edit := wapi.CreateWindowEx(0, "EDIT", "",
		xcc.WS_(0x40000000|0x10000000)|style, // WS_CHILD|WS_VISIBLE|style
		0, 0, d.px(10), d.px(24), parent, id, module, 0)
	if edit == 0 {
		return 0
	}
	d.applyFlatEditFont(edit, kind)
	flatEdits.Store(edit, flatEditState{owner: d, kind: kind, password: style&editPassword != 0, multiline: style&editMultiline != 0})
	if style&editPassword != 0 {
		setEditPasswordVisible(edit, false)
	}
	if ok, _, _ := editSubclass.Call(edit, flatEditCallback, 301, uintptr(style&editMultiline)); ok == 0 {
		flatEdits.Delete(edit)
		wapi.DestroyWindow(edit)
		return 0
	}
	return edit
}

func setEditPasswordVisible(edit uintptr, visible bool) {
	mask := uintptr(editPasswordMaskChar)
	if visible {
		mask = 0
	}
	wapi.SendMessageW(edit, 0x00CC, mask, 0) // EM_SETPASSWORDCHAR
	if value, ok := flatEdits.Load(edit); ok {
		state := value.(flatEditState)
		state.password, state.passwordVisible = true, visible
		flatEdits.Store(edit, state)
	}
	invalidate(edit)
}

func setEditCue(hwnd uintptr, cue string) {
	value, ok := flatEdits.Load(hwnd)
	if !ok {
		return
	}
	state := value.(flatEditState)
	if state.cue != cue {
		state.cue = cue
		flatEdits.Store(hwnd, state)
		procInvalidateRect.Call(hwnd, 0, 1)
	}
}

func flatEditProc(hwnd, msg, wParam, lParam, id, multiline uintptr) uintptr {
	if msg == 0x0102 && wParam == vkTabKey && multiline == 0 {
		return 0
	}
	if msg == 0x0082 { // WM_NCDESTROY
		flatEdits.Delete(hwnd)
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	value, ok := flatEdits.Load(hwnd)
	if !ok {
		return ret
	}
	state := value.(flatEditState)
	if msg == 0x000C && state.password {
		// WM_SETTEXT can reset the edit's password mask; restore the tracked state.
		mask := uintptr(editPasswordMaskChar)
		if state.passwordVisible {
			mask = 0
		}
		wapi.SendMessageW(hwnd, 0x00CC, mask, 0)
	}
	if state.cue == "" {
		return ret
	}
	switch msg {
	case 0x000C, 0x0102, 0x0300, 0x0302, 0x0303, 0x0304: // set text, character, cut, paste, clear, undo
		procInvalidateRect.Call(hwnd, 0, 1)
	case uintptr(wapi.WM_PAINT):
		if wapi.GetWindowTextLengthW(hwnd) == 0 {
			dc := acquireDC(hwnd)
			if dc != 0 {
				state.paintCue(hwnd, dc)
				freeDC(hwnd, dc)
			}
		}
	case 0x0318: // WM_PRINTCLIENT
		if wParam != 0 && wapi.GetWindowTextLengthW(hwnd) == 0 {
			state.paintCue(hwnd, wParam)
		}
	}
	return ret
}

func (s flatEditState) paintCue(hwnd, dc uintptr) {
	var r wapi.RECT
	if !wapi.GetClientRect(hwnd, &r) {
		return
	}
	d := s.owner
	r.Left += d.px(2)
	r.Right -= d.px(2)
	ink := d.activeTheme().Text3
	if s.multiline {
		// 多行输入框占位符按顶部对齐绘制（首行微距 px(2)），与左上角光标严格对齐。
		r.Top += d.px(2)
		s.cueLines(dc, r, flatEditBoundFont(hwnd), ink)
		return
	}
	d.painter.textLeft(dc, r, flatEditBoundFont(hwnd), ink, s.cue)
}

// cueLines draws wrapped, top-aligned placeholder text without single-line flags.
func (s flatEditState) cueLines(dc uintptr, r wapi.RECT, font uintptr, ink uint32) {
	if fb := monoCJKFallback(font); fb != 0 && containsCJK(s.cue) {
		font = fb
	}
	chars, err := windows.UTF16FromString(s.cue)
	if err != nil || len(chars) <= 1 || font == 0 || dc == 0 {
		return
	}
	prev, _, _ := procSelectObject.Call(dc, font)
	setBkMode.Call(dc, 1) // TRANSPARENT
	setTextColor.Call(dc, colorRef(ink))
	drawClientText.Call(dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1),
		uintptr(unsafe.Pointer(&r)), dtNoPrefix|dtWordBreak)
	if prev != 0 {
		procSelectObject.Call(dc, prev)
	}
	runtime.KeepAlive(chars)
}

// layoutFlatSingleLineEdit 按 Win32 真实字高把单行 EDIT 垂直居中放进圆角外壳。
//
//	editH = tmHeight + scale(2)（不超过 shellH - scale(4)）
//	editY = shell.Min.Y + (shellH - editH)/2
//	editX = shell.Min.X + scale(10)，editW = shellW - scale(20) - trailingIcon
//
// trailingIcon 为右侧眼睛/清除图标预留的宽度（0 表示无）。
func (d *nativeWindow) layoutFlatSingleLineEdit(edit uintptr, shell wapi.RECT, kind flatEditKind, trailingIcon int32) wapi.RECT {
	if edit == 0 {
		return wapi.RECT{}
	}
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
	r := wapi.RECT{Left: editX, Top: editY, Right: editX + editW, Bottom: editY + editH}
	moveWindow.Call(edit, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 1)
	return r
}

// layoutFlatMultiLineEdit 多行输入：只做统一内边距，不做垂直居中。
func (d *nativeWindow) layoutFlatMultiLineEdit(edit uintptr, shell wapi.RECT) wapi.RECT {
	if edit == 0 {
		return wapi.RECT{}
	}
	r := wapi.RECT{
		Left:   shell.Left + d.px(6),
		Top:    shell.Top + d.px(6),
		Right:  shell.Right - d.px(6),
		Bottom: shell.Bottom - d.px(6),
	}
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return wapi.RECT{}
	}
	moveWindow.Call(edit, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 1)
	return r
}

// Rebind every live EDIT, including code fields in owned windows.
func (d *nativeWindow) refreshFlatEditFonts() {
	flatEdits.Range(func(k, v any) bool {
		st := v.(flatEditState)
		if st.owner == d {
			d.applyFlatEditFont(k.(uintptr), st.kind)
		}
		return true
	})
}
