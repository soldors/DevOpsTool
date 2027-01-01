package widget

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
)

var (
	// ErrBatchUnsupported reports a source without the optional atomic
	// TableBatchSource interface. Batch editing never falls back to per-cell
	// CellEditor.Apply calls.
	ErrBatchUnsupported = errors.New("winui: source does not support atomic batch edits")
	ErrBatchNoEditor    = errors.New("winui: batch editing requires a configured CellEditor")
	ErrBatchNoSelection = errors.New("winui: no cell selection for batch edit")
	ErrBatchOutOfBounds = errors.New("winui: batch edit target is outside the grid")
	ErrBatchReadOnly    = errors.New("winui: batch edit target is not editable")
	ErrBatchStale       = errors.New("winui: batch edit request is stale")
	ErrBatchConflict    = errors.New("winui: batch edit expected value no longer matches")
	ErrBatchLimit       = errors.New("winui: batch edit exceeds limits")
	ErrBatchEditing     = errors.New("winui: finish or cancel the active cell edit first")
	ErrBatchNoUndo      = errors.New("winui: no batch edit to undo")
	ErrBatchNoRedo      = errors.New("winui: no batch edit to redo")
	ErrBatchInvalid     = errors.New("winui: invalid batch edit request")
)

// TableBatchEdit is one stable-key write: Old is the caller-visible value that
// must still be present when the batch commits, and New is the replacement.
type TableBatchEdit struct {
	Row, Column uint64
	Old, New    string
}

// TableBatchSource is the optional atomic batch interface implemented by a
// TableRows source. TableVersion must change whenever cell values, row
// membership/order or other view-affecting state changes. ApplyTableBatch must
// verify version and every Old value atomically before changing any cell, then
// apply the complete batch or nothing; the caller guarantees atomicity. The
// framework invokes it exactly once per accepted PasteTSV/Fill/Undo/Redo.
type TableBatchSource interface {
	TableRows
	TableVersion() uint64
	ApplyTableBatch(version uint64, edits []TableBatchEdit) error
}

// TableBatchError preserves the first failing stable target and its current
// view coordinates. ViewRow/ViewColumn are -1 when the error is not tied to a
// concrete grid cell.
type TableBatchError struct {
	Err        error
	Target     CellTarget
	ViewRow    int
	ViewColumn int
	Message    string
}

func (e *TableBatchError) Error() string {
	if e == nil {
		return "<nil>"
	}
	var b strings.Builder
	b.WriteString("winui: batch edit")
	if e.ViewRow >= 0 || e.ViewColumn >= 0 {
		fmt.Fprintf(&b, " at row %d col %d", e.ViewRow, e.ViewColumn)
	}
	if e.Target.Row != 0 || e.Target.Column != 0 {
		fmt.Fprintf(&b, " (keys %d,%d)", e.Target.Row, e.Target.Column)
	}
	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}
	if e.Err != nil {
		b.WriteString(": ")
		b.WriteString(e.Err.Error())
	}
	return b.String()
}

func (e *TableBatchError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func newBatchError(err error, message string) *TableBatchError {
	return &TableBatchError{Err: err, ViewRow: -1, ViewColumn: -1, Message: message}
}

func newBatchErrorAt(err error, target CellTarget, viewRow, viewCol int, message string) *TableBatchError {
	return &TableBatchError{Err: err, Target: target, ViewRow: viewRow, ViewColumn: viewCol, Message: message}
}

// TableBatchResult reports a committed batch. Version is the source's version
// after ApplyTableBatch; the history entry records the pre-commit version.
type TableBatchResult struct {
	Applied int
	Version uint64
}

// TableBatchEditor performs controlled rectangular TSV paste, batch fill and
// (when History is non-nil) bounded undo/redo. It keeps no table data; callers
// own one History per table and clear it on source replacement/window close.
// The zero value is usable with default limits and no history.
type TableBatchEditor struct {
	History *TableHistory
	Limits  TableTextLimits
}

func (e *TableBatchEditor) limits() TableTextLimits {
	if e == nil {
		return TableTextLimits{}.normalized()
	}
	return e.Limits.normalized()
}

func (e *TableBatchEditor) history() *TableHistory {
	if e == nil {
		return nil
	}
	return e.History
}

type tableColumnSignature struct {
	key             uint64
	width, minWidth int32
	hidden          bool
	sort            int
}

func batchColumnSignature(cols []Column) []tableColumnSignature {
	out := make([]tableColumnSignature, len(cols))
	for i, c := range cols {
		out[i] = tableColumnSignature{key: c.Key, width: c.Width, minWidth: c.MinWidth, hidden: c.Hidden, sort: c.Sort}
	}
	return out
}

func sameBatchColumns(a, b []tableColumnSignature) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TableBatchRequest is an opaque context captured before an asynchronous
// Window.ReadText result arrives. ApplyPaste/ApplyFill reject it if the
// selection, visible column layout/frozen state, row membership/order,
// editor, row count or TableBatchSource version changed in the meantime.
type TableBatchRequest struct {
	valid           bool
	version         uint64
	editor          *CellEditor
	source          any
	horizontal      bool
	frozen          int
	columns         []tableColumnSignature
	selAnchorRow    uint64
	selActiveRow    uint64
	selAnchorCol    uint64
	selActiveCol    uint64
	selAnchorIndex  int
	selActiveIndex  int
	rowLow, rowHigh int
	colLow, colHigh int
	topRowKey       uint64
	topColKey       uint64
	topRowIndex     int
	topColPos       int
	total           int
	firstRowKey     uint64
	lastRowKey      uint64
}

// Capture snapshots the current cell selection and visible layout for a later
// ApplyPaste/ApplyFill. It validates editor/selection/source support up front.
func (e *TableBatchEditor) Capture(t *Table, src TableRows, total int, cols []Column) (TableBatchRequest, error) {
	var zero TableBatchRequest
	if t == nil {
		return zero, newBatchError(ErrBatchInvalid, "table is nil")
	}
	if t.Editor == nil {
		return zero, newBatchError(ErrBatchNoEditor, "")
	}
	if t.Editing() {
		return zero, newBatchError(ErrBatchEditing, "")
	}
	s := t.CellSelection
	if s == nil || !s.Active() || src == nil || total <= 0 {
		return zero, newBatchError(ErrBatchNoSelection, "")
	}
	batchSrc, ok := src.(TableBatchSource)
	if !ok || !sameBatchSource(batchSrc, batchSrc) {
		return zero, newBatchError(ErrBatchUnsupported, "")
	}
	if !s.Revalidate(src, total, cols) {
		return zero, newBatchError(ErrBatchNoSelection, "selection endpoints are missing from current rows/visible columns")
	}
	keys := visibleColumnKeys(cols)
	loC, hiC, ok := visibleColRange(cols, s.anchorCol, s.activeCol)
	if !ok || len(keys) == 0 || loC < 0 || hiC >= len(keys) {
		return zero, newBatchError(ErrBatchNoSelection, "no visible selection columns")
	}
	rowLow, rowHigh := min(s.anchorIndex, s.activeIndex), max(s.anchorIndex, s.activeIndex)
	if rowLow < 0 || rowHigh >= total {
		return zero, newBatchError(ErrBatchNoSelection, "selection row is outside current rows")
	}
	topRowKey, topColKey := src.RowKey(rowLow), keys[loC]
	if topRowKey == 0 || topColKey == 0 {
		return zero, newBatchError(ErrBatchInvalid, "source row/column key is zero")
	}
	req := TableBatchRequest{
		valid: true, version: batchSrc.TableVersion(), editor: t.Editor, source: src,
		horizontal: t.Horizontal, frozen: t.Frozen, columns: batchColumnSignature(cols),
		selAnchorRow: s.anchorRow, selActiveRow: s.activeRow,
		selAnchorCol: s.anchorCol, selActiveCol: s.activeCol,
		selAnchorIndex: s.anchorIndex, selActiveIndex: s.activeIndex,
		rowLow: rowLow, rowHigh: rowHigh, colLow: loC, colHigh: hiC,
		topRowKey: topRowKey, topColKey: topColKey, topRowIndex: rowLow, topColPos: loC,
		total: total, firstRowKey: src.RowKey(0), lastRowKey: src.RowKey(total - 1),
	}
	return req, nil
}

func (e *TableBatchEditor) validateRequest(t *Table, src TableRows, total int, cols []Column, req TableBatchRequest) (TableBatchSource, error) {
	target := CellTarget{Row: req.topRowKey, Column: req.topColKey}
	fail := func(err error, message string) (TableBatchSource, error) {
		return nil, newBatchErrorAt(err, target, req.topRowIndex, req.topColPos, message)
	}
	if !req.valid {
		return nil, newBatchError(ErrBatchInvalid, "request was not captured")
	}
	if t == nil || t.Editor == nil {
		return fail(ErrBatchNoEditor, "")
	}
	if t.Editing() {
		return fail(ErrBatchEditing, "")
	}
	if src == nil || total <= 0 {
		return fail(ErrBatchStale, "source or row count changed")
	}
	batchSrc, ok := src.(TableBatchSource)
	if !ok || !sameBatchSource(batchSrc, batchSrc) {
		return fail(ErrBatchUnsupported, "")
	}
	if !sameBatchSource(req.source, src) {
		return fail(ErrBatchStale, "source changed")
	}
	if t.Editor != req.editor {
		return fail(ErrBatchStale, "editor changed")
	}
	if total != req.total {
		return fail(ErrBatchStale, "row count changed")
	}
	if t.Horizontal != req.horizontal || t.Frozen != req.frozen || !sameBatchColumns(batchColumnSignature(cols), req.columns) {
		return fail(ErrBatchStale, "column layout changed")
	}
	s := t.CellSelection
	if s == nil || !s.Active() ||
		s.anchorRow != req.selAnchorRow || s.activeRow != req.selActiveRow ||
		s.anchorCol != req.selAnchorCol || s.activeCol != req.selActiveCol ||
		s.anchorIndex != req.selAnchorIndex || s.activeIndex != req.selActiveIndex {
		return fail(ErrBatchStale, "selection changed")
	}
	if batchSrc.TableVersion() != req.version {
		return fail(ErrBatchStale, "source version changed")
	}
	keys := visibleColumnKeys(cols)
	if req.topColPos < 0 || req.topColPos >= len(keys) || keys[req.topColPos] != req.topColKey {
		return fail(ErrBatchStale, "anchor column changed")
	}
	if req.topRowIndex < 0 || req.topRowIndex >= total {
		return fail(ErrBatchStale, "anchor row changed")
	}
	if src.RowKey(0) != req.firstRowKey || src.RowKey(total-1) != req.lastRowKey ||
		src.RowKey(req.topRowIndex) != req.topRowKey {
		return fail(ErrBatchStale, "view rows changed")
	}
	return batchSrc, nil
}

func sameBatchSource(stored any, current TableRows) bool {
	if stored == nil || current == nil {
		return false
	}
	a, b := reflect.ValueOf(stored), reflect.ValueOf(current)
	if !a.IsValid() || !b.IsValid() || a.Type() != b.Type() {
		return false
	}
	// A comparable struct can still contain an interface holding a slice.
	if !a.Comparable() || !b.Comparable() || (a.Kind() == reflect.Pointer && (a.IsNil() || b.IsNil())) {
		return false
	}
	return a.Equal(b)
}

type batchPlan struct {
	edits      []TableBatchEdit
	rowIndices []int
	viewCols   []int
}

func (e *TableBatchEditor) buildPlan(t *Table, batchSrc TableBatchSource, src TableRows, total int, cols []Column,
	topRowIndex, topColPos, rows, colsCount int, version uint64, limits TableTextLimits,
	newValue func(r, c int) string) (*batchPlan, error) {
	keys := visibleColumnKeys(cols)
	failAt := func(err error, viewRow, viewCol int, message string) (*batchPlan, error) {
		target := CellTarget{}
		if viewRow >= 0 && viewRow < total {
			target.Row = src.RowKey(viewRow)
		}
		if viewCol >= 0 && viewCol < len(keys) {
			target.Column = keys[viewCol]
		}
		return nil, newBatchErrorAt(err, target, viewRow, viewCol, message)
	}
	if rows <= 0 || colsCount <= 0 {
		return nil, newBatchError(ErrBatchInvalid, "empty batch rectangle")
	}
	if rows > limits.MaxRows || colsCount > limits.MaxCols {
		return failAt(ErrBatchLimit, topRowIndex, topColPos, "batch rows/columns exceed limits")
	}
	cellCount, ok := tableCellCount36Safe(rows, colsCount, limits.MaxCells)
	if !ok {
		return failAt(ErrBatchLimit, topRowIndex, topColPos, "batch cell count exceeds limit")
	}
	if topRowIndex < 0 || topColPos < 0 || topRowIndex >= total || topColPos >= len(keys) {
		return failAt(ErrBatchOutOfBounds, topRowIndex, topColPos, "batch anchor is outside the grid")
	}
	if colsCount > len(keys)-topColPos {
		return failAt(ErrBatchOutOfBounds, topRowIndex, len(keys), "batch columns exceed visible columns")
	}
	if rows > total-topRowIndex {
		return failAt(ErrBatchOutOfBounds, total, topColPos, "batch rows exceed available rows")
	}
	plan := &batchPlan{
		edits:      make([]TableBatchEdit, 0, cellCount),
		rowIndices: make([]int, 0, cellCount),
		viewCols:   make([]int, 0, cellCount),
	}
	for r := 0; r < rows; r++ {
		rowIdx := topRowIndex + r
		rowKey := src.RowKey(rowIdx)
		if rowKey == 0 {
			return failAt(ErrBatchStale, rowIdx, topColPos, "source row key is zero")
		}
		for c := 0; c < colsCount; c++ {
			colPos := topColPos + c
			colKey := keys[colPos]
			if colKey == 0 {
				return failAt(ErrBatchInvalid, rowIdx, colPos, "source column key is zero")
			}
			if t.Editor.Editable != nil && !t.Editor.Editable(rowKey, colKey) {
				return failAt(ErrBatchReadOnly, rowIdx, colPos, "cell is not editable")
			}
			old := src.CellText(rowIdx, colKey)
			// Clone each new value so neither the source nor history can keep
			// the full input text alive through a field substring.
			next := newValue(r, c)
			plan.edits = append(plan.edits, TableBatchEdit{Row: rowKey, Column: colKey, Old: old, New: next})
			plan.rowIndices = append(plan.rowIndices, rowIdx)
			plan.viewCols = append(plan.viewCols, colPos)
		}
	}
	if batchSrc.TableVersion() != version {
		return nil, newBatchErrorAt(ErrBatchStale, CellTarget{Row: plan.edits[0].Row, Column: plan.edits[0].Column},
			plan.rowIndices[0], plan.viewCols[0], "source version changed during preflight")
	}
	return plan, nil
}

func (e *TableBatchEditor) commitPlan(t *Table, batchSrc TableBatchSource, plan *batchPlan, version uint64, updateSelection, record bool) (TableBatchResult, error) {
	var zero TableBatchResult
	if plan == nil || len(plan.edits) == 0 {
		return zero, newBatchError(ErrBatchInvalid, "empty batch plan")
	}
	first := CellTarget{Row: plan.edits[0].Row, Column: plan.edits[0].Column}
	if batchSrc.TableVersion() != version {
		return zero, newBatchErrorAt(ErrBatchStale, first, plan.rowIndices[0], plan.viewCols[0], "source version changed before commit")
	}
	if err := batchSrc.ApplyTableBatch(version, plan.edits); err != nil {
		var be *TableBatchError
		if errors.As(err, &be) && be != nil {
			if (be.ViewRow < 0 || be.ViewColumn < 0) && (be.Target.Row != 0 || be.Target.Column != 0) {
				for i, edit := range plan.edits {
					if edit.Row == be.Target.Row && edit.Column == be.Target.Column {
						be.ViewRow, be.ViewColumn = plan.rowIndices[i], plan.viewCols[i]
						break
					}
				}
			}
			return zero, be
		}
		// A plain source error is normally tied to the first target; callers
		// that need exact per-cell detail can return *TableBatchError above.
		return zero, newBatchErrorAt(err, first, plan.rowIndices[0], plan.viewCols[0], "batch commit failed")
	}
	result := TableBatchResult{Applied: len(plan.edits), Version: batchSrc.TableVersion()}
	if record {
		if h := e.history(); h != nil {
			h.push(version, plan.edits, plan.rowIndices)
		}
	}
	if updateSelection && t != nil && t.CellSelection != nil && len(plan.edits) > 0 {
		s := t.CellSelection
		s.anchorRow, s.anchorCol, s.anchorIndex = plan.edits[0].Row, plan.edits[0].Column, plan.rowIndices[0]
		last := len(plan.edits) - 1
		s.activeRow, s.activeCol, s.activeIndex = plan.edits[last].Row, plan.edits[last].Column, plan.rowIndices[last]
	}
	return result, nil
}

// PasteTSV captures the current target, parses rectangular text and applies
// it atomically through TableBatchSource. The target rectangle starts at the
// top-left of the current CellSelection rectangle (minimum row index and
// leftmost visible selected column) and extends by the TSV dimensions; its
// previous selection size is only an anchor selector. Overflow, read-only
// cells, stale request/version, limit violations or any source error leave all
// cells, selection, source and history unchanged.
func (e *TableBatchEditor) PasteTSV(t *Table, src TableRows, total int, cols []Column, text string) (TableBatchResult, error) {
	var zero TableBatchResult
	req, err := e.Capture(t, src, total, cols)
	if err != nil {
		return zero, err
	}
	return e.ApplyPaste(t, src, total, cols, req, text)
}

// ApplyPaste parses and commits text using a previously captured request.
// Use Window.ReadText with Capture before the asynchronous read and ApplyPaste
// in its callback to reject results after view/source changes or window close.
func (e *TableBatchEditor) ApplyPaste(t *Table, src TableRows, total int, cols []Column, req TableBatchRequest, text string) (TableBatchResult, error) {
	var zero TableBatchResult
	batchSrc, err := e.validateRequest(t, src, total, cols, req)
	if err != nil {
		return zero, err
	}
	limits := e.limits()
	grid, perr := ParseTableTSV(text, limits)
	if perr != nil {
		return zero, newBatchErrorAt(perr, CellTarget{Row: req.topRowKey, Column: req.topColKey},
			req.topRowIndex, req.topColPos, "paste text rejected")
	}
	if len(grid) == 0 || len(grid[0]) == 0 {
		return zero, newBatchErrorAt(ErrTableTSVEmpty, CellTarget{Row: req.topRowKey, Column: req.topColKey},
			req.topRowIndex, req.topColPos, "paste text rejected")
	}
	plan, err := e.buildPlan(t, batchSrc, src, total, cols, req.topRowIndex, req.topColPos,
		len(grid), len(grid[0]), req.version, limits, func(r, c int) string { return strings.Clone(grid[r][c]) })
	if err != nil {
		return zero, err
	}
	return e.commitPlan(t, batchSrc, plan, req.version, true, true)
}

// Fill applies one value to every cell of the current CellSelection rectangle.
func (e *TableBatchEditor) Fill(t *Table, src TableRows, total int, cols []Column, value string) (TableBatchResult, error) {
	var zero TableBatchResult
	req, err := e.Capture(t, src, total, cols)
	if err != nil {
		return zero, err
	}
	return e.ApplyFill(t, src, total, cols, req, value)
}

// ApplyFill commits a previously captured fill value.
func (e *TableBatchEditor) ApplyFill(t *Table, src TableRows, total int, cols []Column, req TableBatchRequest, value string) (TableBatchResult, error) {
	var zero TableBatchResult
	batchSrc, err := e.validateRequest(t, src, total, cols, req)
	if err != nil {
		return zero, err
	}
	limits := e.limits()
	if len(value) > limits.MaxBytes {
		return zero, newBatchErrorAt(ErrBatchLimit, CellTarget{Row: req.topRowKey, Column: req.topColKey},
			req.topRowIndex, req.topColPos, "fill value exceeds byte limit")
	}
	// All targets can share one immutable copy, even for large fills.
	value = strings.Clone(value)
	rows, colsCount := req.rowHigh-req.rowLow+1, req.colHigh-req.colLow+1
	plan, err := e.buildPlan(t, batchSrc, src, total, cols, req.rowLow, req.colLow,
		rows, colsCount, req.version, limits, func(_, _ int) string { return value })
	if err != nil {
		return zero, err
	}
	return e.commitPlan(t, batchSrc, plan, req.version, false, true)
}

// Undo applies the inverse of the most recent successful batch through the
// same version, editability, bounds and old-value validation and one atomic
// ApplyTableBatch call. A conflict or source error leaves the history cursor
// and all cells unchanged.
func (e *TableBatchEditor) Undo(t *Table, src TableRows, total int, cols []Column) (TableBatchResult, error) {
	return e.historyStep(t, src, total, cols, true)
}

// Redo reapplies the most recently undone batch through the same validation
// and atomic commit path. Failures leave the redo cursor unchanged.
func (e *TableBatchEditor) Redo(t *Table, src TableRows, total int, cols []Column) (TableBatchResult, error) {
	return e.historyStep(t, src, total, cols, false)
}

func (e *TableBatchEditor) historyStep(t *Table, src TableRows, total int, cols []Column, undo bool) (TableBatchResult, error) {
	var zero TableBatchResult
	h := e.history()
	noEntry := ErrBatchNoUndo
	if !undo {
		noEntry = ErrBatchNoRedo
	}
	if h == nil {
		return zero, newBatchError(noEntry, "no history configured")
	}
	var entry tableHistoryEntry
	var ok bool
	if undo {
		entry, ok = h.peekUndo()
	} else {
		entry, ok = h.peekRedo()
	}
	if !ok {
		return zero, newBatchError(noEntry, "")
	}
	if t == nil {
		return zero, newBatchError(ErrBatchInvalid, "table is nil")
	}
	if t.Editor == nil {
		return zero, newBatchError(ErrBatchNoEditor, "")
	}
	if t.Editing() {
		return zero, newBatchError(ErrBatchEditing, "")
	}
	if src == nil || total <= 0 {
		return zero, newBatchError(ErrBatchStale, "source is empty")
	}
	batchSrc, ok := src.(TableBatchSource)
	if !ok || !sameBatchSource(batchSrc, batchSrc) {
		return zero, newBatchError(ErrBatchUnsupported, "")
	}
	limits := e.limits()
	if len(entry.Edits) == 0 {
		return zero, newBatchError(ErrBatchInvalid, "empty history entry")
	}
	if len(entry.Edits) > limits.MaxCells {
		return zero, newBatchErrorAt(ErrBatchLimit, CellTarget{Row: entry.Edits[0].Row, Column: entry.Edits[0].Column}, -1, -1, "history batch exceeds cell limit")
	}
	keys := visibleColumnKeys(cols)
	colPositions := make(map[uint64]int, len(keys))
	for i, k := range keys {
		if k != 0 {
			if _, exists := colPositions[k]; !exists {
				colPositions[k] = i
			}
		}
	}
	version := batchSrc.TableVersion()
	plan := &batchPlan{
		edits:      make([]TableBatchEdit, 0, len(entry.Edits)),
		rowIndices: make([]int, 0, len(entry.Edits)),
		viewCols:   make([]int, 0, len(entry.Edits)),
	}
	// After a reorder, resolve all stale hints with at most one traversal.
	var rowPositions map[uint64]int
	for i, stored := range entry.Edits {
		target := CellTarget{Row: stored.Row, Column: stored.Column}
		colPos, exists := colPositions[stored.Column]
		if !exists {
			return zero, newBatchErrorAt(ErrBatchStale, target, -1, -1, "target column is hidden or removed")
		}
		hint := -1
		if i < len(entry.Hints) {
			hint = entry.Hints[i]
		}
		rowIdx := hint
		if hint < 0 || hint >= total || src.RowKey(hint) != stored.Row {
			if rowPositions == nil {
				rowPositions = make(map[uint64]int)
				for _, edit := range entry.Edits {
					rowPositions[edit.Row] = -1
				}
				left := len(rowPositions)
				for j := 0; j < total && left > 0; j++ {
					key := src.RowKey(j)
					if idx, needed := rowPositions[key]; needed && idx < 0 {
						rowPositions[key] = j
						left--
					}
				}
			}
			rowIdx = rowPositions[stored.Row]
		}
		if rowIdx < 0 {
			return zero, newBatchErrorAt(ErrBatchStale, target, -1, -1, "target row is missing")
		}
		if t.Editor.Editable != nil && !t.Editor.Editable(stored.Row, stored.Column) {
			return zero, newBatchErrorAt(ErrBatchReadOnly, target, rowIdx, colPos, "cell is not editable")
		}
		oldValue, newValue := stored.New, stored.Old // undo: new -> old
		if !undo {
			oldValue, newValue = stored.Old, stored.New
		}
		current := src.CellText(rowIdx, stored.Column)
		if current != oldValue {
			return zero, newBatchErrorAt(ErrBatchConflict, target, rowIdx, colPos, "current value differs from expected old value")
		}
		plan.edits = append(plan.edits, TableBatchEdit{Row: stored.Row, Column: stored.Column, Old: oldValue, New: newValue})
		plan.rowIndices = append(plan.rowIndices, rowIdx)
		plan.viewCols = append(plan.viewCols, colPos)
	}
	if batchSrc.TableVersion() != version {
		return zero, newBatchErrorAt(ErrBatchStale, CellTarget{Row: plan.edits[0].Row, Column: plan.edits[0].Column},
			plan.rowIndices[0], plan.viewCols[0], "source version changed during history validation")
	}
	result, err := e.commitPlan(t, batchSrc, plan, version, false, false)
	if err != nil {
		return zero, err
	}
	if undo {
		h.commitUndo(plan.rowIndices)
	} else {
		h.commitRedo(plan.rowIndices)
	}
	return result, nil
}
