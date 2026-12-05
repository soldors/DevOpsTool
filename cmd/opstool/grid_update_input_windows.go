package main

import (
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
)

type gridCellInput struct {
	hwnd    uintptr
	session *session
	edit    *gridEditState
	cell    gridEditCell
	initial string
	// 编辑数据页：直接写 editStagedState（本批不落库）。
	staged      *editStagedState
	startedNull bool
	startedText string
	modified    bool
	reused      bool
}

var gridCellInputOwners sync.Map

var gridCellInputCallback uintptr
var gridCellInputOnce sync.Once

func (d *nativeWindow) startGridCellInput(hit hitRegion) bool {
	s, ok := d.currentResultRowHit(hit.action)
	if !ok || s.gridEdit == nil {
		return false
	}
	d.finishGridCellInput(true)
	if s.editTable != nil {
		return d.startEditTableCellInput(s, hit)
	}
	edit := s.gridEdit
	cell := gridEditCell{hit.action.resultRow.sourceIndex, d.columnIndexByKey(s.result, hit.action.a)}
	if s.result != edit.result || !edit.allowed[cell.column] || edit.committing {
		if edit.loading {
			d.setToast("正在读取源表和主键")
		}
		return false
	}
	if target, current := d.liveSQLTarget(s); !current || target != edit.target || target.ReadOnly {
		d.setToast("执行目标或写权限已改变，请重新查询")
		return true
	}
	old, ok := gridOldValue(s.result.raw.Rows[cell.row][cell.column])
	if !ok || (!old.null && (len(old.text) > 1000 || strings.ContainsAny(old.text, "\x00\r\n"))) {
		d.setToast("该值无法在表格中安全地直接编辑")
		return true
	}
	value, changed := edit.changes[cell]
	if !changed {
		value = old
	}
	hwnd := d.createFlatEdit(d.hwnd, xcc.WS_(0x0080|0x00800000), flatEditUI)
	if hwnd == 0 {
		return false
	}
	wapi.SendMessageW(hwnd, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(value.text))))
	wapi.SendMessageW(hwnd, 0x00C5, 1000, 0)        // EM_SETLIMITTEXT
	wapi.SendMessageW(hwnd, 0x00B1, 0, ^uintptr(0)) // EM_SETSEL
	d.gridInput = &gridCellInput{hwnd: hwnd, session: s, edit: edit, cell: cell, initial: value.text}
	gridCellInputOwners.Store(hwnd, d)
	gridCellInputOnce.Do(func() { gridCellInputCallback = syscall.NewCallback(gridCellInputProc) })
	editSubclass.Call(hwnd, gridCellInputCallback, 109, 0)
	r := hit.rect
	r.Bottom = min(r.Bottom, d.gridPaint.body.Bottom-d.px(10))
	if r.Bottom <= r.Top+d.px(8) {
		d.finishGridCellInput(false)
		return true
	}
	d.layoutFlatSingleLineEdit(hwnd, r, flatEditUI, 0)
	wapi.SetFocus(hwnd)
	return true
}

func gridCellInputProc(hwnd, message, key, lParam, id, ref uintptr) uintptr {
	if owner, ok := gridCellInputOwners.Load(hwnd); ok {
		d := owner.(*nativeWindow)
		switch message {
		case 0x0100: // WM_KEYDOWN
			if key == 9 { // Tab / Shift+Tab
				shift := d.shiftPressed()
				d.finishGridCellInput(true)
				step := int32(1)
				if shift {
					step = -1
				}
				d.moveEditTableCellInput(step)
				return 0
			}
			if key == vkReturn || key == vkEscape {
				d.finishGridCellInput(key == vkReturn)
				wapi.SetFocus(d.hwnd)
				return 0
			}
		case 0x0008: // WM_KILLFOCUS
			d.finishGridCellInput(true)
			return 0
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, message, key, lParam)
	return ret
}

func (d *nativeWindow) finishGridCellInput(save bool) {
	input := d.gridInput
	if input == nil {
		return
	}
	d.gridInput = nil
	text := nativeEditText(input.hwnd)
	if input.staged != nil {
		// 编辑数据页：落盘到本地暂存；输入层隐藏复用，绝不销毁。
		if save {
			d.stageEditTableCell(input, text)
		}
		showWindowNative.Call(input.hwnd, 0) // SW_HIDE
		d.invalidate()
		return
	}
	gridCellInputOwners.Delete(input.hwnd)
	destroyWindowW.Call(input.hwnd)
	if save && text != input.initial {
		d.stageGridCell(input.session, input.edit, input.cell, gridEditValue{text: text})
	}
	d.invalidate()
}

func (d *nativeWindow) stageGridCell(s *session, edit *gridEditState, cell gridEditCell, value gridEditValue) {
	if s == nil || edit == nil || s.gridEdit != edit || s.result != edit.result || edit.committing || !edit.allowed[cell.column] {
		return
	}
	if target, ok := d.liveSQLTarget(s); !ok || target != edit.target || target.ReadOnly {
		d.setToast("执行目标或写权限已改变，请重新查询")
		return
	}
	if _, err := gridBindValue(edit.columns[cell.column], value, edit.target.Driver == "oracle"); err != nil {
		d.setToast(err.Error())
		return
	}
	old, ok := gridOldValue(s.result.raw.Rows[cell.row][cell.column])
	if !ok {
		return
	}
	edit.revision++
	if value == old {
		delete(edit.changes, cell)
	} else {
		edit.changes[cell] = value
	}
	d.invalidate()
}

// startEditTableCellInput 在编辑数据页启动唯一 gridCellInput（不落库）。
func (d *nativeWindow) startEditTableCellInput(s *session, hit hitRegion) bool {
	st := s.editTable
	if st == nil || st.readOnly || st.reason != "" || st.loading || !st.loaded || s.result == nil || s.result.raw == nil {
		return false
	}
	if !d.editTableCellEditable(s, hit.action.a) {
		d.setToast("该列不可编辑（定位列/只读结构）")
		return true
	}
	col := d.columnIndexByKey(s.result, hit.action.a)
	row := hit.action.resultRow.sourceIndex
	if row < 0 || row >= len(s.result.raw.Rows) && row < st.staged.baseRows {
		return false
	}
	if col < 0 || col >= len(s.result.raw.Columns) {
		return false
	}
	var original editCellValue
	if row < st.staged.baseRows {
		old, ok := gridOldValue(s.result.raw.Rows[row][col])
		if !ok {
			d.setToast("该值无法在表格中安全地直接编辑")
			return true
		}
		original = editCellValue{IsNull: old.null, Text: old.text}
	} else {
		original = editCellValue{IsNull: true}
	}
	value := st.staged.cellValue(row, col, original)
	hwnd := d.gridInputHWND()
	if hwnd == 0 {
		return false
	}
	wapi.SendMessageW(hwnd, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(value.Text))))
	d.resetEditModified(hwnd)
	wapi.SendMessageW(hwnd, 0x00B1, 0, ^uintptr(0)) // EM_SETSEL 全选
	d.gridInput = &gridCellInput{hwnd: hwnd, session: s, cell: gridEditCell{row: row, column: col},
		initial: value.Text, staged: &st.staged, startedNull: value.IsNull,
		startedText: value.Text, reused: true}
	r := hit.rect
	if body := d.gridPaint.body; body.Bottom > body.Top {
		r.Top = max32(r.Top, body.Top)
		r.Bottom = min32(r.Bottom, body.Bottom)
	}
	d.layoutFlatSingleLineEdit(hwnd, r, flatEditUI, 0)
	showWindowNative.Call(hwnd, 5) // SW_SHOW
	wapi.SetFocus(hwnd)
	return true
}

// gridInputHWND 返回唯一的输入层窗口（首次创建，之后隐藏复用）。
func (d *nativeWindow) gridInputHWND() uintptr {
	if d.gridInputHwnd != 0 {
		return d.gridInputHwnd
	}
	hwnd := d.createFlatEdit(d.hwnd, xcc.WS_(0x0080|0x00800000), flatEditUI)
	if hwnd == 0 {
		return 0
	}
	wapi.SendMessageW(hwnd, 0x00C5, 1000, 0) // EM_SETLIMITTEXT
	gridCellInputOwners.Store(hwnd, d)
	gridCellInputOnce.Do(func() { gridCellInputCallback = syscall.NewCallback(gridCellInputProc) })
	editSubclass.Call(hwnd, gridCellInputCallback, 109, 0)
	d.gridInputHwnd = hwnd
	return hwnd
}

// resetEditModified 清除 EDIT 的修改标记（用于"未输入直接确认保持 NULL"）。
func (d *nativeWindow) resetEditModified(hwnd uintptr) {
	wapi.SendMessageW(hwnd, 0x00B8, 0, 0) // EM_SETMODIFY(FALSE)
}

// stageEditTableCell 把输入写回本地暂存（NULL 语义在此收口）。
func (d *nativeWindow) stageEditTableCell(input *gridCellInput, text string) {
	if input == nil || input.staged == nil || input.session == nil {
		return
	}
	st := input.session.editTable
	if st == nil {
		return
	}
	row, col := input.cell.row, input.cell.column
	if input.startedNull && text == "" {
		// 原值 NULL 且用户未输入：保持 NULL（不误写成空串）。
		return
	}
	var original editCellValue
	if row < st.staged.baseRows && input.session.result != nil && input.session.result.raw != nil {
		old, ok := gridOldValue(input.session.result.raw.Rows[row][col])
		if !ok {
			return
		}
		original = editCellValue{IsNull: old.null, Text: old.text}
	} else {
		original = editCellValue{IsNull: true}
	}
	st.staged.ensure()
	st.staged.setCell(row, col, editCellValue{Text: text}, original)
}

// moveEditTableCellInput 在已渲染的可编辑单元格之间跳转（Tab/Shift+Tab）。
func (d *nativeWindow) moveEditTableCellInput(step int32) {
	s := d.app.currentSession()
	if s == nil || s.editTable == nil || d.gridInput == nil {
		return
	}
	cells := d.editTableHitsOrdered(s)
	if len(cells) == 0 {
		return
	}
	current := gridEditCell{row: d.gridInput.cell.row, column: d.gridInput.cell.column}
	idx := -1
	for i, region := range cells {
		row := region.action.resultRow.sourceIndex
		col := d.columnIndexByKey(s.result, region.action.a)
		if row == current.row && col == current.column {
			idx = i
			break
		}
	}
	next := idx + int(step)
	if idx < 0 {
		next = 0
	}
	if next < 0 {
		next = 0
	}
	if next >= len(cells) {
		return
	}
	// 目标若因横向滚动不可见：先复位横向滚动，由下一帧重新注册命中。
	d.startGridCellInput(cells[next])
}

// shiftPressed 返回 Shift 是否按下（Tab 方向判定）。
func (d *nativeWindow) shiftPressed() bool {
	ret, _, _ := getKeyState.Call(0x10)
	return ret&0x8000 != 0
}
