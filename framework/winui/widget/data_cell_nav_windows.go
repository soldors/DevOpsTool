package widget

import (
	"math"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

const cellAutoScrollInterval = 50 * time.Millisecond

func visibleColumnKeys(cols []Column) []uint64 {
	keys := make([]uint64, 0, len(cols))
	for _, c := range cols {
		if !c.Hidden && c.Key != 0 {
			keys = append(keys, c.Key)
		}
	}
	return keys
}

func p18Scale(n, dpi int32) int32 {
	if n < 0 {
		n = 0
	}
	return int32((int64(n)*int64(dpi) + 48) / 96)
}

func (t *Table) visibleEdgeColumnKey(first bool, cols []Column) uint64 {
	if len(t.columns) > 0 {
		if first {
			return t.columns[0].key
		}
		return t.columns[len(t.columns)-1].key
	}
	keys := visibleColumnKeys(cols)
	if len(keys) == 0 {
		return 0
	}
	if first {
		return keys[0]
	}
	return keys[len(keys)-1]
}

// SelectAllCells selects the full filtered result across all non-hidden
// columns using only the two endpoint row keys and current visible-column
// order. It never scans rows and never calls CellText. An empty source or an
// all-hidden column set clears the selection.
func (t *Table) SelectAllCells(src TableRows, total int, cols []Column) bool {
	if t == nil || t.CellSelection == nil {
		return false
	}
	s := t.CellSelection
	keys := visibleColumnKeys(cols)
	if src == nil || total <= 0 || len(keys) == 0 {
		s.Clear()
		t.stopCellDrag()
		return true
	}
	first, last := src.RowKey(0), src.RowKey(total-1)
	if first == 0 || last == 0 {
		s.Clear()
		return false
	}
	s.anchorRow, s.activeRow = first, last
	s.anchorCol, s.activeCol = keys[0], keys[len(keys)-1]
	s.anchorIndex, s.activeIndex = 0, total-1
	t.stopCellDrag()
	return true
}

// RevalidateCells relocates the cell selection and any active cell editor by
// stable keys after sorting/filtering/paging/column changes. Call it before
// Draw, like CellSelection.Revalidate; Draw itself remains O(viewport).
func (t *Table) RevalidateCells(src TableRows, total int, cols []Column) bool {
	if t == nil {
		return false
	}
	editOK := t.revalidateCellEdit(src, total, cols)
	if t.CellSelection == nil || !t.CellSelection.Active() {
		return editOK
	}
	return t.CellSelection.Revalidate(src, total, cols) && editOK
}

func (t *Table) currentCell(src TableRows, total int, cols []Column, s *CellSelection) (rowIdx int, rowKey, colKey uint64, ok bool) {
	if s != nil && s.Active() && s.Revalidate(src, total, cols) {
		rowIdx, rowKey, colKey = s.activeIndex, s.activeRow, s.activeCol
		if rowIdx < 0 || rowIdx >= total || src.RowKey(rowIdx) != rowKey {
			return 0, 0, 0, false
		}
		return rowIdx, rowKey, colKey, true
	}
	if src == nil || total <= 0 {
		return 0, 0, 0, false
	}
	rowIdx = max(0, min(t.Offset, total-1))
	rowKey = src.RowKey(rowIdx)
	colKey = t.visibleEdgeColumnKey(true, cols)
	if rowKey == 0 || colKey == 0 {
		return 0, 0, 0, false
	}
	return rowIdx, rowKey, colKey, true
}

func (t *Table) revealCell(total int, cols []Column, rowIdx int, colKey uint64) {
	if t == nil {
		return
	}
	if t.Visible > 0 {
		maxOff := max(0, total-t.Visible)
		if rowIdx < t.Offset {
			t.Offset = rowIdx
		} else if rowIdx >= t.Offset+t.Visible {
			t.Offset = rowIdx - t.Visible + 1
		}
		t.Offset = max(0, min(t.Offset, maxOff))
	}
	if t.Horizontal {
		t.revealColumn(cols, colKey)
	}
}

func (t *Table) revealColumn(cols []Column, colKey uint64) {
	if t == nil || t.dpi <= 0 || t.view.Right <= t.view.Left || colKey == 0 {
		return
	}
	var totalW, targetStart, targetW, frozenW int64
	pos := 0
	found := false
	for _, c := range cols {
		if c.Hidden {
			continue
		}
		w := int64(p18Scale(min(32767, max(32, c.MinWidth, c.Width)), t.dpi))
		if c.Key == colKey {
			targetStart, targetW, found = totalW, w, true
		}
		totalW += w
		if pos < t.frozenUsed {
			frozenW += w
		}
		pos++
	}
	if !found || targetStart < frozenW {
		return
	}
	bodyW := int64(t.view.Right - t.view.Left)
	overflow := max(int64(0), totalW-bodyW)
	shift := (int64(t.ScrollX)*int64(t.dpi) + 48) / 96
	shift = min(shift, overflow)
	if targetStart-shift < frozenW {
		shift = targetStart - frozenW
	}
	if targetStart+targetW-shift > bodyW {
		shift = targetStart + targetW - bodyW
	}
	shift = max(int64(0), min(shift, overflow))
	logical := min(int64(math.MaxInt32), (shift*96+int64(t.dpi)/2)/int64(t.dpi))
	t.ScrollX = int32(logical)
}

// Key handles cell-mode keyboard navigation: arrows move, Shift extends,
// Home/End jump to the first/last visible column of the row, Ctrl+Home/End
// jump to the table's first/last row and non-hidden column, PageUp/PageDown
// move by one viewport and Ctrl+A selects all filtered non-hidden columns.
// F2 begins editing the active/selected cell when Editor is configured.
// Row mode (CellSelection == nil) is untouched. Navigation scrolls only by
// incremental Offset/ScrollX changes and never scans all rows.
func (t *Table) Key(src TableRows, total int, cols []Column, ev host.KeyEvent) bool {
	if t == nil || t.CellSelection == nil || ev.Alt {
		return false
	}
	s := t.CellSelection
	if ev.Ctrl && ev.Key == 'A' {
		return t.SelectAllCells(src, total, cols)
	}
	if t.Editor != nil && t.Editor.editing {
		return ev.Key == 0x71 && !ev.Ctrl
	}
	if src == nil || total <= 0 {
		return false
	}
	if ev.Key == 0x71 && !ev.Ctrl { // F2
		if t.Editor == nil {
			return false
		}
		rowKey, colKey, ok := t.editTargetFromSelection(src, total, cols)
		if !ok {
			return false
		}
		return t.BeginEdit(src, total, cols, rowKey, colKey)
	}
	if ev.Ctrl && ev.Key != 36 && ev.Key != 35 {
		return false
	}
	keys := visibleColumnKeys(cols)
	if len(keys) == 0 {
		if ev.Key == 36 || ev.Key == 35 {
			s.Clear()
			return true
		}
		return false
	}
	rowIdx, curRowKey, colKey, ok := t.currentCell(src, total, cols, s)
	if !ok {
		return false
	}
	destIdx, destColKey := rowIdx, colKey
	curPos := 0
	for i, k := range keys {
		if k == colKey {
			curPos = i
			break
		}
	}
	page := max(1, t.Visible)
	switch ev.Key {
	case 37: // Left
		destColKey = keys[max(0, curPos-1)]
	case 39: // Right
		destColKey = keys[min(len(keys)-1, curPos+1)]
	case 38: // Up
		destIdx = max(0, rowIdx-1)
	case 40: // Down
		destIdx = min(total-1, rowIdx+1)
	case 33: // PageUp
		destIdx = max(0, rowIdx-page)
	case 34: // PageDown
		destIdx = min(total-1, rowIdx+page)
	case 36: // Home / Ctrl+Home
		if ev.Ctrl {
			destIdx, destColKey = 0, keys[0]
		} else {
			destColKey = t.visibleEdgeColumnKey(true, cols)
		}
	case 35: // End / Ctrl+End
		if ev.Ctrl {
			destIdx, destColKey = total-1, keys[len(keys)-1]
		} else {
			destColKey = t.visibleEdgeColumnKey(false, cols)
		}
	default:
		return false
	}
	destRowKey := src.RowKey(destIdx)
	if destRowKey == 0 || destColKey == 0 {
		return false
	}
	if ev.Shift {
		if s.Active() {
			if ai := s.anchorIndex; ai < 0 || ai >= total || src.RowKey(ai) != s.anchorRow {
				s.anchorIndex = -1
			}
			s.extendCell(destRowKey, destColKey, destIdx)
		} else {
			s.setCell(curRowKey, colKey, rowIdx)
			s.extendCell(destRowKey, destColKey, destIdx)
		}
	} else {
		s.setCell(destRowKey, destColKey, destIdx)
	}
	t.revealCell(total, cols, destIdx, destColKey)
	if ev.Ctrl && t.Horizontal && (ev.Key == 36 || ev.Key == 35) {
		if ev.Key == 36 {
			t.ScrollX = 0
		} else {
			t.ScrollX = t.MaxScrollX
		}
	}
	return true
}

func (t *Table) pointOutsideBody(pt gfx.Point) bool {
	return t != nil && (t.body.Right > t.body.Left && t.body.Bottom > t.body.Top) &&
		(pt.X < t.body.Left || pt.X >= t.body.Right || pt.Y < t.body.Top || pt.Y >= t.body.Bottom)
}

func (t *Table) stopCellAuto() {
	if t != nil {
		t.auto = false
		t.autoAt = time.Time{}
	}
}

func (t *Table) stopCellDrag() {
	if t == nil {
		return
	}
	t.cellDrag = false
	t.stopCellAuto()
	t.dragWidget = 0
	t.dragCommand = 0
}

// DragCellsWithPress is the cell-mode drag entry for views implementing
// host.DragPressView. It preserves DragCells semantics and additionally uses
// the host-generated PressInfo: a double click on an editable body cell in
// cell mode is not claimed, so host's normal same-target release delivers one
// Activate with Double=true (and F2/Enter/Esc/Tab edit commands keep working).
func (t *Table) DragCellsWithPress(src TableRows, total int, pt gfx.Point, start bool, press host.PressInfo) bool {
	if t == nil {
		return false
	}
	if start {
		if press.Double && t.Editor != nil && t.CellSelection != nil && src != nil && total > 0 {
			if r, colKey, ok := t.cellAtPoint(pt); ok && r.index >= 0 && r.index < total &&
				src.RowKey(r.index) == r.key && t.canEditCell(r.key, colKey) {
				t.stopCellDrag()
				return false
			}
		}
		t.dragWidget, t.dragCommand = press.Widget, press.Command
		if !t.dragCells(src, total, pt, true, press.Shift) {
			t.dragWidget, t.dragCommand = 0, 0
			return false
		}
		return true
	}
	return t.dragCells(src, total, pt, false, press.Shift)
}

func (t *Table) beforeCellDraw(f *host.Frame, total int, top, line int32) bool {
	if t == nil || !t.cellDrag || f == nil {
		return false
	}
	if t.dragWidget != 0 {
		owner, cmd, ok := f.DragOwner()
		if !ok || owner != t.dragWidget || cmd != t.dragCommand {
			t.stopCellDrag()
			return false
		}
	}
	if !t.auto || t.body.Right <= t.body.Left || t.body.Bottom <= t.body.Top {
		return false
	}
	if t.Offset != t.autoOffset || t.ScrollX != t.autoScrollX {
		// An external page/scroll change invalidates the drag's viewport
		// anchors. Stop both time-driven scrolling and the active cell drag so
		// later mouse movement cannot continue selecting on a different page.
		t.stopCellDrag()
		return false
	}
	pt := t.dragPoint
	if pt.X >= t.body.Left && pt.X < t.body.Right && pt.Y >= t.body.Top && pt.Y < t.body.Bottom {
		t.stopCellAuto()
		return false
	}
	now := time.Now()
	if now.Before(t.autoAt) {
		f.WakeAt(t.autoAt)
		return false
	}
	moved := false
	dirY := 0
	if pt.Y < t.body.Top {
		dirY = -1
	} else if pt.Y >= t.body.Bottom {
		dirY = 1
	}
	if dirY != 0 && t.Visible > 0 {
		next := max(0, min(t.Offset+dirY, max(0, total-t.Visible)))
		if next != t.Offset {
			t.Offset = next
			moved = true
		}
	}
	dirX := 0
	if pt.X < t.body.Left {
		dirX = -1
	} else if pt.X >= t.body.Right {
		dirX = 1
	}
	if dirX != 0 && t.Horizontal && t.MaxScrollX > 0 {
		next := max(int64(0), min(int64(t.ScrollX)+int64(dirX)*48, int64(t.MaxScrollX)))
		if int32(next) != t.ScrollX {
			t.ScrollX = int32(next)
			moved = true
		}
	}
	if !moved {
		t.stopCellAuto()
		return false
	}
	t.autoAt = now.Add(cellAutoScrollInterval)
	f.WakeAt(t.autoAt)
	return true
}

func (t *Table) extendAutoCell(src TableRows, total int, pt gfx.Point, rowTop int32) {
	if t.CellSelection == nil || src == nil || total <= 0 || len(t.columns) == 0 || t.Visible <= 0 || t.line <= 0 {
		return
	}
	first := t.Offset
	last := min(total-1, first+t.Visible-1)
	rowIdx := last
	if pt.Y < t.body.Top {
		rowIdx = first
	} else if pt.Y < t.body.Bottom {
		y := max(pt.Y, rowTop)
		rowIdx = first + int((y-rowTop)/t.line)
	}
	rowIdx = max(0, min(total-1, rowIdx))
	rowKey := src.RowKey(rowIdx)
	if rowKey == 0 {
		return
	}
	colKey := t.columns[0].key
	if pt.X >= t.body.Right {
		colKey = t.columns[len(t.columns)-1].key
	} else if pt.X >= t.body.Left {
		for _, c := range t.columns {
			if pt.X >= c.box.Left && pt.X < c.box.Right {
				colKey = c.key
				break
			}
		}
	}
	s := t.CellSelection
	if s.Active() {
		if s.anchorIndex < 0 || s.anchorIndex >= total || src.RowKey(s.anchorIndex) != s.anchorRow {
			s.anchorIndex = -1
		}
		s.extendCell(rowKey, colKey, rowIdx)
	} else {
		s.setCell(rowKey, colKey, rowIdx)
	}
}
