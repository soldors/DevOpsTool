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
	old, ok := gridOldValue(s.result.active().raw.Rows[cell.row][cell.column])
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
	procDestroyWindow.Call(input.hwnd)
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
	old, ok := gridOldValue(s.result.active().raw.Rows[cell.row][cell.column])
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
	if st == nil || st.readOnly || st.reason != "" || st.loading || !st.loaded || s.result == nil || s.result.active().raw == nil {
		return false
	}
	if !d.editTableCellEditable(s, hit.action.a) {
		d.setToast("该列不可编辑（定位列/只读结构）")
		return true
	}
	col := d.columnIndexByKey(s.result, hit.action.a)
	row := hit.action.resultRow.sourceIndex
	if row < 0 || row >= len(s.result.active().raw.Rows) && row < st.staged.baseRows {
		return false
	}
	if col < 0 || col >= len(s.result.active().raw.Columns) {
		return false
	}
	var original editCellValue
	if row < st.staged.baseRows {
		old, ok := gridOldValue(s.result.active().raw.Rows[row][col])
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
		r.Top = max(r.Top, body.Top)
		r.Bottom = min(r.Bottom, body.Bottom)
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

// moveEditTableCellInput 在可编辑单元格之间跳转（Tab/Shift+Tab）：
// 行末折到下一行首列、行首退到上一行末列；目标列在横向视口外时先滚动再定位。
func (d *nativeWindow) moveEditTableCellInput(step int32) {
	s := d.app.currentSession()
	if s == nil || s.editTable == nil || s.result == nil || s.result.active().raw == nil {
		return
	}
	cols := len(s.result.active().raw.Columns)
	rows := len(s.result.active().raw.Rows) + len(s.editTable.staged.inserts)
	if cols == 0 || rows == 0 {
		return
	}
	cur := gridEditCell{row: 0, column: 0}
	if d.gridInput != nil {
		cur = d.gridInput.cell
	}
	at := func(row, col int) gridEditCell { return gridEditCell{row: row, column: col} }
	next := cur
	for attempt := 0; attempt < cols*rows; attempt++ {
		if step > 0 {
			next = at(next.row, next.column+1)
			if next.column >= cols {
				next = at(next.row+1, 0)
			}
			if next.row >= rows {
				next = at(0, 0)
			}
		} else {
			next = at(next.row, next.column-1)
			if next.column < 0 {
				next = at(next.row-1, cols-1)
			}
			if next.row < 0 {
				next = at(rows-1, cols-1)
			}
		}
		label := s.result.active().raw.Columns[next.column].Name
		if d.editTableCellEditable(s, label) {
			break
		}
	}
	if next == cur {
		return
	}
	if rect, ok := d.editTableCellRect(s, next.row, next.column); ok {
		d.positionGridInput(s, next, rect)
	}
}

// editTableCellRect 计算指定单元格在数据视口内的目标矩形（必要时调整横向滚动）。
func (d *nativeWindow) editTableCellRect(s *session, row, col int) (wapi.RECT, bool) {
	body := d.gridPaint.body
	if body.Bottom <= body.Top || s.result == nil || s.result.active().raw == nil {
		return wapi.RECT{}, false
	}
	rowH := d.preferenceRowHeight(tableRowHeight)
	dc, _, _ := procGetDC.Call(d.hwnd)
	if dc == 0 {
		return wapi.RECT{}, false
	}
	widths, offsets, _ := d.gridLayout.columnGeometry(d, dc, s.result, body.Right-body.Left)
	procReleaseDC.Call(d.hwnd, dc)
	if col < 0 || col >= len(widths) {
		return wapi.RECT{}, false
	}
	// 目标列在视口外：把它滚到左侧（右移）或右侧（左移），并保持行完整可见。
	if body.Left+int32(offsets[col])-s.view.gridScrollX < body.Left {
		s.view.gridScrollX = int32(offsets[col])
	} else if body.Left+int32(offsets[col])-s.view.gridScrollX+widths[col] > body.Right {
		s.view.gridScrollX = int32(offsets[col]) + widths[col] - (body.Right - body.Left)
	}
	s.view.gridScrollX = max(0, min(s.view.gridScrollLimit, s.view.gridScrollX))
	cell := box(body.Left+int32(offsets[col])-s.view.gridScrollX,
		body.Top+int32(row)*rowH-int32(s.view.gridScrollY), widths[col], rowH)
	if cell.Right <= body.Left || cell.Left >= body.Right || cell.Bottom <= body.Top || cell.Top >= body.Bottom {
		return wapi.RECT{}, false
	}
	d.invalidate()
	return cell, true
}

// positionGridInput 把唯一输入层直接定位到目标单元格（不依赖下一次绘制）。
func (d *nativeWindow) positionGridInput(s *session, cell gridEditCell, rect wapi.RECT) {
	if d.gridInputHwnd == 0 {
		return
	}
	var original editCellValue
	if cell.row < s.editTable.staged.baseRows {
		if old, ok := gridOldValue(s.result.active().raw.Rows[cell.row][cell.column]); ok {
			original = editCellValue{IsNull: old.null, Text: old.text}
		}
	} else {
		original = editCellValue{IsNull: true}
	}
	value := s.editTable.staged.cellValue(cell.row, cell.column, original)
	wapi.SendMessageW(d.gridInputHwnd, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(value.Text))))
	wapi.SendMessageW(d.gridInputHwnd, 0x00B1, 0, ^uintptr(0))
	d.gridInput = &gridCellInput{hwnd: d.gridInputHwnd, session: s, cell: cell,
		initial: value.Text, staged: &s.editTable.staged, startedNull: value.IsNull,
		startedText: value.Text, reused: true}
	d.layoutFlatSingleLineEdit(d.gridInputHwnd, rect, flatEditUI, 0)
	showWindowNative.Call(d.gridInputHwnd, 5)
	wapi.SetFocus(d.gridInputHwnd)
}

// shiftPressed 返回 Shift 是否按下（Tab 方向判定）。
func (d *nativeWindow) shiftPressed() bool {
	ret, _, _ := getKeyState.Call(0x10)
	return ret&0x8000 != 0
}
