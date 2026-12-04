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
	gridCellInputOwners.Delete(input.hwnd)
	text := nativeEditText(input.hwnd)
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
