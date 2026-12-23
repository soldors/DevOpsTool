package main

// edit_table_render_windows.go · 编辑数据页：脏状态渲染、缓存斜体 NULL 字体、
// 网格单元格右键菜单与滚动前落盘。

import (
	"runtime"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"golang.org/x/sys/windows"

	"opstool/internal/core"
)

// gridNullFont 惰性创建并缓存斜体 NULL 字体（按 DPI 重建）。
func (d *nativeWindow) gridNullFont() uintptr {
	if d.gridNullItalicFont != 0 && d.gridNullFontDPI == d.dpi {
		return d.gridNullItalicFont
	}
	d.releaseGridNullFont()
	face, _ := windows.UTF16PtrFromString("Consolas")
	height := -((10*d.dpi + 48) / 96)
	const clearTypeQuality = 5
	font, _, _ := createFont.Call(uintptr(height), 0, 0, 0, 400, 1 /* italic */, 0, 0, 1, 0, 0, clearTypeQuality, 0,
		uintptr(unsafe.Pointer(face)))
	runtime.KeepAlive(face)
	d.gridNullItalicFont, d.gridNullFontDPI = font, d.dpi
	return font
}

// releaseGridNullFont 成对释放缓存字体。
func (d *nativeWindow) releaseGridNullFont() {
	if d.gridNullItalicFont != 0 {
		procDeleteObject.Call(d.gridNullItalicFont)
		d.gridNullItalicFont = 0
		d.gridNullFontDPI = 0
	}
}

// releaseGridInputWindow 在 WM_DESTROY 显式销毁唯一输入层与缓存字体。
func (d *nativeWindow) releaseGridInputWindow() {
	h := d.gridInputHwnd
	d.gridInput = nil
	d.gridInputHwnd = 0
	if h != 0 {
		gridCellInputOwners.Delete(h)
		procDestroyWindow.Call(h)
	}
	d.releaseGridNullFont()
}

// editRowDecoration 返回展示行对应的原始行与状态（-1 表示未提交新增行）。
func editRowDecoration(s *session, displayRow int) (orig int, inserted, deleted, conflict bool) {
	if s == nil || s.editTable == nil {
		return -1, false, false, false
	}
	st := &s.editTable.staged
	orig = -1
	if displayRow >= 0 && displayRow < len(s.editTable.displayOrigRow) {
		orig = s.editTable.displayOrigRow[displayRow]
	}
	if orig < 0 {
		return -1, true, false, false
	}
	return orig, false, st.deletes[orig], st.conflicts[orig] != ""
}

// editCellModified 返回某原始单元格是否处于脏修改态。
func editCellModified(s *session, orig, col int) bool {
	if s == nil || s.editTable == nil || orig < 0 {
		return false
	}
	_, ok := s.editTable.staged.updates[editCellKey{row: orig, col: col}]
	return ok
}

// editRowColors 返回双主题脏状态底色。
func (d *nativeWindow) editRowColors(deleted, inserted, conflict bool) (row, cell uint32) {
	amber := themeEditModifiedBg
	green := themeEditAddedBg
	red := themeEditRemovedBg
	if d.app.theme.dark {
		amber = themeEditModifiedDarkBg
		green = themeEditAddedDarkBg
		red = themeEditRemovedDarkBg
	}
	row = 0
	switch {
	case deleted:
		row = red
	case inserted:
		row = green
	case conflict:
		row = red
	}
	return row, amber
}

// paintEditRowDecoration 在单元格绘制前叠加行/格底色；返回是否已修改格。
func (d *nativeWindow) paintEditRowDecoration(dc uintptr, s *session, displayRow, colIdx int, lineR, cell wapi.RECT) bool {
	if s == nil || s.editTable == nil {
		return false
	}
	orig, inserted, deleted, conflict := editRowDecoration(s, displayRow)
	if lineR.Right > lineR.Left {
		if rowColor, _ := d.editRowColors(deleted, inserted, conflict); rowColor != 0 {
			d.painter.fillRect(dc, lineR, rowColor)
		}
	}
	modified := editCellModified(s, orig, colIdx)
	if modified {
		_, cellColor := d.editRowColors(deleted, inserted, conflict)
		d.painter.fillRect(dc, intersectRect(cell, wapi.RECT{Left: cell.Left, Top: cell.Top, Right: cell.Right, Bottom: cell.Bottom}), cellColor)
		// 右上角实心小三角角标。
		size := d.px(7)
		x0, y0 := cell.Right-d.px(2), cell.Top+d.px(1)
		for i := int32(0); i < size; i++ {
			drawCrispHLine(d.painter, dc, x0-size+i, y0+i, size-i, themeEditModifiedMark)
		}
	}
	if deleted {
		// 文字中段 1px 柔和删除线（绘制在文字之后由调用方补）。
		mid := (cell.Top + cell.Bottom) / 2
		drawCrispHLine(d.painter, dc, cell.Left+d.px(14), mid, max(0, cell.Right-cell.Left-d.px(20)), blendColor(d.painter.col().Text, themeEditRemovedStrike, 0.5))
	}
	if conflict {
		d.painter.roundFrame(dc, box(cell.Left, cell.Top, cell.Right-cell.Left, cell.Bottom-cell.Top), d.px(2), themeEditInvalidOutline, 2)
	}
	return modified
}

// editGridMenuTarget 记录本次右键命中的目标（菜单项回调使用）。
type editGridMenuTarget struct {
	sessionID int
	row, col  int
}

// onGridCellRightClick 打开单元格右键菜单（编辑数据页追加三项编辑动作）。
func (d *nativeWindow) onGridCellRightClick(x, y int32) bool {
	hit, ok := d.hits.at(x, y)
	if !ok || hit.action.kind != "cell" {
		return false
	}
	s := d.app.currentSession()
	if s == nil || s.result == nil {
		return false
	}
	d.finishGridCellInput(true)
	col := d.columnIndexByKey(s.result, hit.action.a)
	row := hit.action.resultRow.sourceIndex
	if col < 0 {
		return false
	}
	items := []explorerMenuEntry{{label: "复制单元格", kind: "cell-copy", icon: menuIconCopy}}
	if s.editTable != nil {
		editable := d.editTableCellEditable(s, hit.action.a) && !s.editTable.loading
		label := "标记删除此行"
		if s.editTable.staged.deletes[row] {
			label = "取消删除此行"
		}
		dirtyCell := editCellModified(s, row, col)
		items = append(items,
			explorerMenuEntry{sep: true},
			explorerMenuEntry{label: "设为 NULL", kind: "cell-set-null", disabled: !editable},
			explorerMenuEntry{label: "撤销此格修改", kind: "cell-undo", disabled: !editable || !dirtyCell},
			explorerMenuEntry{label: label, kind: "cell-toggle-delete", disabled: !editable},
		)
	}
	d.gridMenuTarget = editGridMenuTarget{sessionID: s.id, row: row, col: col}
	rect := d.menuScreenRect(x, y, d.px(192), d.px(160))
	d.showExplorerMenuPopup(s, "", s.assetID, items, "", rect.Left, rect.Top)
	return true
}

// handleGridCellMenuAction 处理单元格右键菜单回调。
func (d *nativeWindow) handleGridCellMenuAction(s *session, kind string) {
	if s == nil {
		return
	}
	if kind == "cell-copy" {
		if hit, ok := d.gridMenuHitCell(s); ok {
			text := hit
			d.copyText(text)
		}
		return
	}
	if s.editTable == nil {
		return
	}
	target := d.gridMenuTarget
	if target.sessionID != s.id || target.row < 0 || target.col < 0 {
		return
	}
	st := &s.editTable.staged
	var original editCellValue
	if target.row < st.baseRows && s.result != nil && s.result.raw != nil {
		if old, ok := gridOldValue(s.result.raw.Rows[target.row][target.col]); ok {
			original = editCellValue{IsNull: old.null, Text: old.text}
		}
	} else {
		original = editCellValue{IsNull: true}
	}
	switch kind {
	case "cell-set-null":
		st.setNull(target.row, target.col, original)
	case "cell-undo":
		st.clearCell(target.row, target.col)
	case "cell-toggle-delete":
		st.toggleDeleteRow(target.row)
	}
	d.invalidate()
}

func (d *nativeWindow) gridMenuHitCell(s *session) (string, bool) {
	target := d.gridMenuTarget
	if target.sessionID != s.id || s.result == nil || s.result.raw == nil {
		return "", false
	}
	if target.row < 0 || target.row >= len(s.result.raw.Rows) {
		return "", false
	}
	if target.col < 0 || target.col >= len(s.result.raw.Rows[target.row]) {
		return "", false
	}
	return s.result.raw.Rows[target.row][target.col].Text, true
}

var _ = core.Cell{}
var (
	getWindowRect   = windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowRect")
	mapWindowPoints = windows.NewLazySystemDLL("user32.dll").NewProc("MapWindowPoints")
	isWindowVisible = windows.NewLazySystemDLL("user32.dll").NewProc("IsWindowVisible")
	getPixelProc    = windows.NewLazySystemDLL("gdi32.dll").NewProc("GetPixel")
	_               = syscall.NewCallback
)
