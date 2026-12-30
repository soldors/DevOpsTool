package widget

import (
	"errors"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// CellTarget identifies an editable cell by stable nonzero row and column keys.
type CellTarget struct {
	Row, Column uint64
}

// ErrCellEditTarget reports that the row or visible column backing an active
// draft disappeared before it could be committed. The draft is cancelled,
// never applied to another row.
var ErrCellEditTarget = errors.New("winui: cell edit target is no longer available")

// CellEditor configures at most one native cell editor for a Table. The caller
// owns the value and assigns its address to Table.Editor in cell mode. The
// embedded host.Edit is mounted on demand for the active cell with a stable
// widget ID, uses CellRect and the table viewport for clipping, and routes
// Enter/Esc/Tab through the caller's commands (Submit/Cancel/Tab). Set those
// command IDs in the same namespace as the view's Activate switch; zero leaves
// the host's existing native Tab order untouched. Apply is the caller's
// validation/commit callback: returning a non-nil error keeps the draft,
// error and native focus open; nil means committed. Editable defaults to all
// body cells when nil. A copy of this value must not be made while editing.
type CellEditor struct {
	Edit     host.Edit
	Editable func(row, column uint64) bool
	Apply    func(target CellTarget, text string) error
	Submit   host.CommandID
	Cancel   host.CommandID
	Tab      host.CommandID

	target     CellTarget
	rowIndex   int
	token      uint64
	err        error
	editing    bool
	wasFocused bool
}

func (t *Table) canEditCell(row, col uint64) bool {
	if t == nil || t.Editor == nil || row == 0 || col == 0 {
		return false
	}
	return t.Editor.Editable == nil || t.Editor.Editable(row, col)
}

func (t *Table) editTargetFromSelection(src TableRows, total int, cols []Column) (rowKey, colKey uint64, ok bool) {
	if t == nil || src == nil || total <= 0 {
		return 0, 0, false
	}
	_, rowKey, colKey, ok = t.currentCell(src, total, cols, t.CellSelection)
	return rowKey, colKey, ok
}

// BeginEdit starts a draft for the cell at stable rowKey/columnKey. The text
// comes from src.CellText exactly once; the row hint is validated against
// src.RowKey and may fall back to a stable-key lookup. A previously active
// draft is discarded without Apply. Editing requires Table.Editor and an
// editable cell; it works in cell mode (CellSelection mounted) or when the
// caller explicitly drives BeginEdit.
func (t *Table) BeginEdit(src TableRows, total int, cols []Column, rowKey, colKey uint64) bool {
	if t == nil || t.Editor == nil || src == nil || total <= 0 || rowKey == 0 || colKey == 0 {
		return false
	}
	if !t.canEditCell(rowKey, colKey) {
		return false
	}
	if _, _, ok := visibleColRange(cols, colKey, colKey); !ok {
		return false
	}
	hint := -1
	for _, r := range t.rows {
		if r.key == rowKey {
			hint = r.index
			break
		}
	}
	idx := findKey(src, total, rowKey, hint)
	if idx < 0 {
		return false
	}
	e := t.Editor
	if e.editing {
		t.closeCellEdit()
	}
	e.target = CellTarget{Row: rowKey, Column: colKey}
	e.rowIndex = idx
	e.token++
	e.err = nil
	e.editing = true
	e.wasFocused = false
	e.Edit.Multiline = false
	e.Edit.Password = false
	e.Edit.Placeholder = ""
	e.Edit.Submit = e.Submit
	e.Edit.Cancel = e.Cancel
	e.Edit.Tab = e.Tab
	e.Edit.Value = src.CellText(idx, colKey)
	e.Edit.RequestFocus()
	return true
}

// BeginEditSelection begins editing the active endpoint of CellSelection.
func (t *Table) BeginEditSelection(src TableRows, total int, cols []Column) bool {
	if t == nil || t.CellSelection == nil || !t.CellSelection.Active() {
		return false
	}
	rowKey, colKey := t.CellSelection.Endpoint()
	return t.BeginEdit(src, total, cols, rowKey, colKey)
}

func (t *Table) closeCellEdit() {
	e := t.Editor
	if e == nil {
		return
	}
	e.editing = false
	e.target = CellTarget{}
	e.rowIndex = -1
	e.err = nil
	e.token++
	e.wasFocused = false
	e.Edit.Value = ""
}

func (t *Table) invalidateCellEdit() {
	e := t.Editor
	if e == nil || !e.editing {
		return
	}
	e.err = ErrCellEditTarget
	e.editing = false
	e.target = CellTarget{}
	e.rowIndex = -1
	e.token++
	e.wasFocused = false
	e.Edit.Value = ""
}

// validateCellEdit is the O(1) per-frame/stale-key guard used by Draw.
func (t *Table) validateCellEdit(src TableRows, total int, cols []Column) {
	e := t.Editor
	if e == nil || !e.editing {
		return
	}
	if src == nil || total <= 0 || e.rowIndex < 0 || e.rowIndex >= total ||
		src.RowKey(e.rowIndex) != e.target.Row || !t.canEditCell(e.target.Row, e.target.Column) {
		t.invalidateCellEdit()
		return
	}
	if _, _, ok := visibleColRange(cols, e.target.Column, e.target.Column); !ok {
		t.invalidateCellEdit()
	}
}

func (t *Table) revalidateCellEdit(src TableRows, total int, cols []Column) bool {
	e := t.Editor
	if e == nil || !e.editing {
		return true
	}
	if src == nil || total <= 0 || !t.canEditCell(e.target.Row, e.target.Column) {
		t.invalidateCellEdit()
		return false
	}
	idx := findKey(src, total, e.target.Row, e.rowIndex)
	if idx < 0 {
		t.invalidateCellEdit()
		return false
	}
	if _, _, ok := visibleColRange(cols, e.target.Column, e.target.Column); !ok {
		t.invalidateCellEdit()
		return false
	}
	e.rowIndex = idx
	return true
}

// SubmitEdit attempts to commit the active draft through Apply. On success it
// closes the editor and returns true; on validation error it keeps the draft,
// error and focus and returns false. Calling it again after success is a no-op.
func (t *Table) SubmitEdit(src TableRows, total int, cols []Column) bool {
	e := t.Editor
	if e == nil || !e.editing {
		return false
	}
	t.validateCellEdit(src, total, cols)
	if !e.editing {
		return false
	}
	if e.Apply != nil {
		if err := e.Apply(e.target, e.Edit.Value); err != nil {
			e.err = err
			return false
		}
	}
	t.closeCellEdit()
	return true
}

// TabEdit commits the active draft and moves to the next/previous editable
// cell in row-major visible-column order. Non-editable cells are skipped,
// hidden columns are skipped and boundaries never wrap. A validation failure
// keeps the current draft, error and focus. A successful commit at a boundary
// closes the editor. The returned value reports whether Apply succeeded.
func (t *Table) TabEdit(w *host.Window, src TableRows, total int, cols []Column, back bool) bool {
	e := t.Editor
	if e == nil || !e.editing {
		return false
	}
	t.validateCellEdit(src, total, cols)
	if !e.editing {
		return false
	}
	oldTarget, oldIdx := e.target, e.rowIndex
	if e.Apply != nil {
		if err := e.Apply(oldTarget, e.Edit.Value); err != nil {
			e.err = err
			return false
		}
	}
	keys := visibleColumnKeys(cols)
	startPos := -1
	for i, k := range keys {
		if k == oldTarget.Column {
			startPos = i
			break
		}
	}
	if startPos < 0 || total <= 0 {
		t.closeCellEdit()
		return true
	}
	var nextIdx int
	var nextCol uint64
	found := false
	if !back {
		for idx := oldIdx; idx < total && !found; idx++ {
			start := 0
			if idx == oldIdx {
				start = startPos + 1
			}
			rk := src.RowKey(idx)
			if rk == 0 {
				continue
			}
			for j := start; j < len(keys); j++ {
				if t.canEditCell(rk, keys[j]) {
					nextIdx, nextCol, found = idx, keys[j], true
					break
				}
			}
		}
	} else {
		for idx := oldIdx; idx >= 0 && !found; idx-- {
			start := len(keys) - 1
			if idx == oldIdx {
				start = startPos - 1
			}
			rk := src.RowKey(idx)
			if rk == 0 {
				continue
			}
			for j := start; j >= 0; j-- {
				if t.canEditCell(rk, keys[j]) {
					nextIdx, nextCol, found = idx, keys[j], true
					break
				}
			}
		}
	}
	if !found {
		t.closeCellEdit()
		return true
	}
	nextRowKey := src.RowKey(nextIdx)
	if nextRowKey == 0 {
		t.closeCellEdit()
		return true
	}
	e.target = CellTarget{Row: nextRowKey, Column: nextCol}
	e.rowIndex = nextIdx
	e.token++
	e.err = nil
	e.editing = true
	e.Edit.Submit = e.Submit
	e.Edit.Cancel = e.Cancel
	e.Edit.Tab = e.Tab
	e.Edit.Value = src.CellText(nextIdx, nextCol)
	e.Edit.RequestFocus()
	if w != nil {
		w.Invalidate()
	}
	return true
}

// CancelEdit closes the editor without calling Apply and discards the draft.
func (t *Table) CancelEdit() bool {
	if t == nil || t.Editor == nil || !t.Editor.editing {
		return false
	}
	t.closeCellEdit()
	return true
}

// Editing reports whether a cell draft is active.
func (t *Table) Editing() bool { return t != nil && t.Editor != nil && t.Editor.editing }

// EditTarget returns the active draft's stable row and column keys, or zeros.
func (t *Table) EditTarget() (row, column uint64) {
	if t == nil || t.Editor == nil || !t.Editor.editing {
		return 0, 0
	}
	return t.Editor.target.Row, t.Editor.target.Column
}

// EditToken returns the current independent draft identifier. It changes on
// every begin, successful commit, cancel or invalid-target cancellation.
func (t *Table) EditToken() uint64 {
	if t == nil || t.Editor == nil {
		return 0
	}
	return t.Editor.token
}

// EditError returns the last validation/target error of the active or last
// draft; it is cleared by a successful commit, Esc cancel or next BeginEdit.
func (t *Table) EditError() error {
	if t == nil || t.Editor == nil {
		return nil
	}
	return t.Editor.err
}

func (t *Table) drawCellEditor(f *host.Frame, id host.WidgetID, cols []Column, src TableRows, total int, rowTop int32) {
	e := t.Editor
	if e == nil || !e.editing {
		return
	}
	editID := host.HashID(id, 4)
	e.Edit.Submit = e.Submit
	e.Edit.Cancel = e.Cancel
	e.Edit.Tab = e.Tab
	box := gfx.Rect{}
	if r, ok := t.CellRect(e.target.Row, e.target.Column); ok {
		box = r
	}
	if _, err := f.Edit(editID, &e.Edit, box, t.body); err != nil {
		t.closeCellEdit()
		e.err = err
		return
	}
	focused := f.FocusedEditID() == editID
	if focused {
		e.wasFocused = true
	} else if e.wasFocused {
		// Focus loss never commits a cell draft. Cancel it so no stale draft
		// can later write into a different view row.
		t.closeCellEdit()
	}
}
