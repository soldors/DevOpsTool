package widget

import (
	"bufio"
	"errors"
	"io"
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

// ExportFormat selects the delimited text encoding used by CellSelection.Write.
// The zero value is ExportTSV.
type ExportFormat uint8

const (
	// ExportTSV separates fields with tabs and quotes cells containing tab, CR, LF or double quote.
	ExportTSV ExportFormat = iota
	// ExportCSV separates fields with commas and quotes cells containing comma, CR, LF or double quote.
	ExportCSV
)

// CellSelection is an optional single rectangular range over a Table's body
// cells. The caller owns the value and enables cell mode by assigning its
// address to Table.CellSelection; a nil Table.CellSelection leaves row
// selection, row TSV and editing unchanged.
//
// A zero CellSelection has no selection and occupies constant space: it stores
// only the two endpoint stable keys (row and column, never zero for a valid
// endpoint) plus row index hints and never a per-row key table. Column ranges
// are resolved in current non-hidden Column slice order, so hidden columns are
// skipped and column reordering is reflected without key maps.
//
// Row hints are validated against TableRows on use. After sorting, filtering,
// paging, replacing data or hiding/moving columns, call Revalidate (typically
// before the next Draw) so endpoints relocate by stable key or safely clear
// when an endpoint row or its visible column is missing. Draw itself never
// scans all rows and suppresses stale-index highlights. Write calls Revalidate
// itself so stale endpoints can never export the wrong records.
type CellSelection struct {
	anchorRow, activeRow     uint64
	anchorCol, activeCol     uint64
	anchorIndex, activeIndex int
}

// Clear removes the selection in O(1) time. It is safe on a nil receiver.
func (s *CellSelection) Clear() {
	if s != nil {
		*s = CellSelection{}
	}
}

// Active reports whether the selection holds a rectangle. It is safe on a nil receiver.
func (s *CellSelection) Active() bool {
	return s != nil && s.anchorRow != 0 && s.activeRow != 0 && s.anchorCol != 0 && s.activeCol != 0
}

// Anchor returns the fixed endpoint's stable row and column keys, or (0, 0).
func (s *CellSelection) Anchor() (row, column uint64) {
	if !s.Active() {
		return 0, 0
	}
	return s.anchorRow, s.anchorCol
}

// Endpoint returns the active (moving) endpoint's stable row and column keys, or (0, 0).
func (s *CellSelection) Endpoint() (row, column uint64) {
	if !s.Active() {
		return 0, 0
	}
	return s.activeRow, s.activeCol
}

// Size returns the rectangle's row count from the last validated row hints and
// column count among non-hidden columns in current cols order. It returns
// (0, 0) when inactive, before row hints are known, or when a column endpoint
// is hidden or absent.
func (s *CellSelection) Size(cols []Column) (rows, columns int) {
	if !s.Active() || s.anchorIndex < 0 || s.activeIndex < 0 {
		return 0, 0
	}
	loC, hiC, ok := visibleColRange(cols, s.anchorCol, s.activeCol)
	if !ok {
		return 0, 0
	}
	return max(s.anchorIndex, s.activeIndex) - min(s.anchorIndex, s.activeIndex) + 1, hiC - loC + 1
}

// Revalidate relocates both endpoint rows by stable key in src and verifies
// that both column keys are non-hidden in cols. Index hints are checked first
// (O(1) per endpoint in the common case); a moved endpoint falls back to one
// linear key search per endpoint. It never runs automatically per frame or per
// drag move. If src is nil/empty, a row key is missing, or an endpoint column
// is hidden or removed, it clears the selection and returns false.
func (s *CellSelection) Revalidate(src TableRows, total int, cols []Column) bool {
	if s == nil {
		return false
	}
	if !s.Active() {
		return false
	}
	if src == nil || total <= 0 {
		s.Clear()
		return false
	}
	ai := findKey(src, total, s.anchorRow, s.anchorIndex)
	ei := findKey(src, total, s.activeRow, s.activeIndex)
	_, _, ok := visibleColRange(cols, s.anchorCol, s.activeCol)
	if ai < 0 || ei < 0 || !ok {
		s.Clear()
		return false
	}
	s.anchorIndex, s.activeIndex = ai, ei
	return true
}

func (s *CellSelection) setCell(rowKey, colKey uint64, rowIdx int) {
	if s == nil {
		return
	}
	if rowKey == 0 || colKey == 0 {
		s.Clear()
		return
	}
	s.anchorRow, s.anchorCol = rowKey, colKey
	s.activeRow, s.activeCol = rowKey, colKey
	s.anchorIndex, s.activeIndex = rowIdx, rowIdx
}

func (s *CellSelection) extendCell(rowKey, colKey uint64, rowIdx int) {
	if s == nil || rowKey == 0 || colKey == 0 {
		return
	}
	if !s.Active() {
		s.setCell(rowKey, colKey, rowIdx)
		return
	}
	s.activeRow, s.activeCol = rowKey, colKey
	s.activeIndex = rowIdx
}

// highlightBounds computes row-index and visible-column-rank bounds for Draw
// without scanning all rows. Row hints are verified in O(1) against src; if
// they no longer match (caller changed data without Revalidate), it returns
// ok=false so stale positions never highlight the wrong rows.
func (s *CellSelection) highlightBounds(src TableRows, total int, cols []Column) (loR, loC, hiR, hiC int, ok bool) {
	if !s.Active() || src == nil || total <= 0 || s.anchorIndex < 0 || s.activeIndex < 0 ||
		s.anchorIndex >= total || s.activeIndex >= total {
		return 0, 0, 0, 0, false
	}
	if src.RowKey(s.anchorIndex) != s.anchorRow || src.RowKey(s.activeIndex) != s.activeRow {
		return 0, 0, 0, 0, false
	}
	loC, hiC, ok = visibleColRange(cols, s.anchorCol, s.activeCol)
	if !ok {
		return 0, 0, 0, 0, false
	}
	return min(s.anchorIndex, s.activeIndex), loC, max(s.anchorIndex, s.activeIndex), hiC, true
}

func visibleColRange(cols []Column, keyA, keyB uint64) (lo, hi int, ok bool) {
	pa, pb := -1, -1
	pos := 0
	for _, c := range cols {
		if c.Hidden {
			continue
		}
		if c.Key == keyA {
			pa = pos
		}
		if c.Key == keyB {
			pb = pos
		}
		pos++
	}
	if pa < 0 || pb < 0 {
		return 0, 0, false
	}
	return min(pa, pb), max(pa, pb), true
}

// cellAtPoint resolves a physical client point against the most recent Draw.
// Frozen columns and clipped columns have non-overlapping boxes in t.columns.
func (t *Table) cellAtPoint(pt gfx.Point) (r visibleRow, colKey uint64, ok bool) {
	if t == nil || t.line <= 0 || pt.X < t.body.Left || pt.X >= t.body.Right || pt.Y < t.body.Top || pt.Y >= t.body.Bottom {
		return visibleRow{}, 0, false
	}
	inCol := false
	for _, c := range t.columns {
		if pt.X >= c.box.Left && pt.X < c.box.Right {
			inCol = c.key != 0
			colKey = c.key
			break
		}
	}
	if !inCol {
		return visibleRow{}, 0, false
	}
	for _, row := range t.rows {
		if pt.Y >= row.top && pt.Y < row.top+t.line {
			if row.key == 0 {
				return visibleRow{}, 0, false
			}
			return row, colKey, true
		}
	}
	return visibleRow{}, 0, false
}

// SelectCellAt selects the cell at physical client point pt in the most recent
// Draw, or extends the existing rectangle to it when shift is true and a
// selection is active. It returns false when cell mode is disabled
// (CellSelection == nil), src is nil/empty, or pt is not on a drawn data cell.
func (t *Table) SelectCellAt(src TableRows, total int, pt gfx.Point, shift bool) bool {
	if t == nil || t.CellSelection == nil || src == nil || total <= 0 {
		return false
	}
	r, colKey, ok := t.cellAtPoint(pt)
	if !ok {
		return false
	}
	idx := r.index
	if idx < 0 || idx >= total || src.RowKey(idx) != r.key {
		idx = findKey(src, total, r.key, r.index)
		if idx < 0 {
			return false
		}
	}
	s := t.CellSelection
	if shift && s.Active() {
		// Keep anchor hints only if they still validate in O(1).
		if ai := s.anchorIndex; ai < 0 || ai >= total || src.RowKey(ai) != s.anchorRow {
			s.anchorIndex = -1
		}
		s.extendCell(r.key, colKey, idx)
	} else {
		s.setCell(r.key, colKey, idx)
	}
	return true
}

// DragCells forwards host.DragView pointer events for cell rectangle selection.
// Forward only drags that are not already handled by Table.Resize, Table.Reorder
// or a ScrollBar:
//
//	func (v *view) Drag(id host.WidgetID, cmd host.CommandID, pt gfx.Point, start bool) bool {
//	    if cmd == tableCmd {
//	        if v.table.Resize(v.cols, id, pt.X, start) { return true }
//	        return v.table.DragCells(v, len(v.keys), pt, start)
//	    }
//	    return false
//	}
//
// Because host's DragView protocol delivers subsequent moves and the release
// position to Drag (suppressing Activate) once start returns true, DragCells
// applies the click selection immediately on press. Header hits (sort and
// optional Reorder), header grips (Resize) and points outside drawn body cells
// return false so Activate and other drag owners keep working. Shift on press
// extends from the current anchor (GetKeyState via win32.Shift()); dragging in
// any direction clamps to the drawn body so edge/corner drags reach the last
// visible cell and column. Moves never scan all rows.
func (t *Table) DragCells(src TableRows, total int, pt gfx.Point, start bool) bool {
	return t.dragCells(src, total, pt, start, start && win32.Shift())
}

func (t *Table) dragCells(src TableRows, total int, pt gfx.Point, start, shift bool) bool {
	if t == nil {
		return false
	}
	if start {
		t.cellDrag = false
		if t.CellSelection == nil || src == nil || total <= 0 {
			return false
		}
		r, colKey, ok := t.cellAtPoint(pt)
		if !ok || r.index < 0 || r.index >= total || src.RowKey(r.index) != r.key {
			return false
		}
		s := t.CellSelection
		if shift && s.Active() {
			if ai := s.anchorIndex; ai < 0 || ai >= total || src.RowKey(ai) != s.anchorRow {
				s.anchorIndex = -1
			}
			s.extendCell(r.key, colKey, r.index)
		} else {
			s.setCell(r.key, colKey, r.index)
		}
		t.cellDrag = true
		return true
	}
	if !t.cellDrag {
		return false
	}
	if t.CellSelection == nil || src == nil || total <= 0 {
		t.cellDrag = false
		return false
	}
	// Clamp to the drawn body rectangle so dragging past an edge selects the
	// boundary visible cell/column. Draw refreshes t.body every frame.
	b := t.body
	if b.Right <= b.Left || b.Bottom <= b.Top {
		return true
	}
	pt.X = min(max(pt.X, b.Left), b.Right-1)
	pt.Y = min(max(pt.Y, b.Top), b.Bottom-1)
	r, colKey, ok := t.cellAtPoint(pt)
	if ok && r.index >= 0 && r.index < total && src.RowKey(r.index) == r.key {
		t.CellSelection.extendCell(r.key, colKey, r.index)
	}
	return true
}

// Write streams the selected rectangle to w as delimited text with CRLF record
// separators without building a whole-string buffer or touching the system
// clipboard. Columns follow current non-hidden cols order (reordered columns
// move with their keys; hidden columns are skipped); rows follow current src
// view order from min to max endpoint index. CellText original text is kept
// verbatim inside quoted fields, with embedded double quotes doubled.
//
// When there is no selection (or s is nil), Write writes nothing and returns
// nil, even when header is true. Write calls Revalidate first; if an endpoint
// row or visible endpoint column is missing it clears the selection, writes
// nothing and returns nil. Any writer failure is returned immediately.
func (s *CellSelection) Write(w io.Writer, src TableRows, total int, cols []Column, format ExportFormat, header bool) error {
	if !s.Revalidate(src, total, cols) {
		return nil
	}
	if w == nil {
		return errors.New("winui: nil export writer")
	}
	if format != ExportTSV && format != ExportCSV {
		return errors.New("winui: unsupported export format")
	}
	loC, hiC, ok := visibleColRange(cols, s.anchorCol, s.activeCol)
	if !ok {
		return nil
	}
	indices := make([]int, 0, hiC-loC+1)
	pos := 0
	for j, c := range cols {
		if c.Hidden {
			continue
		}
		if pos >= loC && pos <= hiC {
			indices = append(indices, j)
		}
		pos++
	}
	if len(indices) == 0 {
		return nil
	}
	delim := byte('\t')
	special := "\t\r\n\""
	if format == ExportCSV {
		delim = ','
		special = ",\"\r\n"
	}
	bw := bufio.NewWriter(w)
	writeField := func(text string) error {
		// A blank CSV line is skipped by readers such as encoding/csv.
		// Quote a single empty field to preserve the selected record.
		if !(format == ExportCSV && len(indices) == 1 && text == "") && !strings.ContainsAny(text, special) {
			_, err := bw.WriteString(text)
			return err
		}
		if err := bw.WriteByte('"'); err != nil {
			return err
		}
		for {
			i := strings.IndexByte(text, '"')
			if i < 0 {
				break
			}
			if _, err := bw.WriteString(text[:i]); err != nil {
				return err
			}
			if _, err := bw.WriteString(`""`); err != nil {
				return err
			}
			text = text[i+1:]
		}
		if _, err := bw.WriteString(text); err != nil {
			return err
		}
		return bw.WriteByte('"')
	}
	writeRow := func(index int) error {
		for k, j := range indices {
			if k > 0 {
				if err := bw.WriteByte(delim); err != nil {
					return err
				}
			}
			c := cols[j]
			text := c.Label
			if index >= 0 {
				text = src.CellText(index, c.Key)
			}
			if err := writeField(text); err != nil {
				return err
			}
		}
		_, err := bw.WriteString("\r\n")
		return err
	}
	if header {
		if err := writeRow(-1); err != nil {
			return err
		}
	}
	loR, hiR := min(s.anchorIndex, s.activeIndex), max(s.anchorIndex, s.activeIndex)
	for i := loR; i <= hiR; i++ {
		if err := writeRow(i); err != nil {
			return err
		}
	}
	return bw.Flush()
}
