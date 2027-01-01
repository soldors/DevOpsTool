package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

// readTableClipboard is the single example seam over Window.ReadText. Tests
// replace it with synthetic text so they never touch the shared clipboard.
var readTableClipboard = func(w *host.Window, done func(string, error)) error {
	return w.ReadText(done)
}

func (d *desk) rows() widget.TableRows { return &d.view }
func (d *desk) rowCount() int          { return d.view.Len() }

// p29ViewRows gives the batch engine the filtered view's stable-key row order
// while forwarding atomic commit/version hooks to the owning desk.
type p29ViewRows struct{ d *desk }

func (r p29ViewRows) RowKey(i int) uint64               { return r.d.view.RowKey(i) }
func (r p29ViewRows) CellText(i int, col uint64) string { return r.d.view.CellText(i, col) }
func (r p29ViewRows) TableVersion() uint64              { return r.d.TableVersion() }
func (r p29ViewRows) ApplyTableBatch(v uint64, e []widget.TableBatchEdit) error {
	return r.d.ApplyTableBatch(v, e)
}
func (d *desk) batchRows() widget.TableBatchSource { return p29ViewRows{d: d} }

func (d *desk) rebuildView() {
	d.view.ResetFiltered(d, d.total(), d.filters, nil, nil)
	d.requestGen++
}

func (d *desk) touchSource() {
	d.version++
	d.requestGen++
}

func (d *desk) filterRow(f *host.Frame, b gfx.Rect) {
	d.boxes = widget.Layout(d.boxes, f, b, widget.Horizontal, 8,
		widget.Track{Min: 130, Grow: 1}, widget.Track{Min: 150, Grow: 1},
		widget.Track{Min: 96}, widget.Track{Min: 64}, widget.Track{Min: 56})
	_, _ = widget.TextField(f, f.ID(20), &d.teamFilter, d.boxes[0])
	_, _ = widget.TextField(f, f.ID(21), &d.taskFilter, d.boxes[1])
	widget.CheckBox(f, f.ID(22), filterCaseCmd, d.boxes[2], "区分大小写", d.filterCase, false)
	widget.Button(f, f.ID(23), applyFilters, d.boxes[3], "筛选", widget.Primary)
	widget.Button(f, f.ID(24), clearFilters, d.boxes[4], "清空", 0)
}

func (d *desk) p29Tools() []widget.Tool {
	cellStyle := widget.Disabled
	if d.tabs.Active == queue && d.cellMode && d.cells.Active() {
		cellStyle = 0
	}
	undoStyle, redoStyle := widget.Disabled, widget.Disabled
	if !d.list.Editing() && d.history.CanUndo() {
		undoStyle = 0
	}
	if !d.list.Editing() && d.history.CanRedo() {
		redoStyle = 0
	}
	restoreStyle := widget.Disabled
	if d.layoutSaved {
		restoreStyle = 0
	}
	return []widget.Tool{
		{Command: pasteCells, Label: "粘贴 TSV", Style: cellStyle},
		{Command: fillCells, Label: "填充选区", Style: cellStyle},
		{Command: undoCells, Label: "撤销", Style: undoStyle},
		{Command: redoCells, Label: "重做", Style: redoStyle},
		{Command: saveLayout, Label: "保存布局"},
		{Command: restoreLayout, Label: "恢复布局", Style: restoreStyle},
	}
}

func (d *desk) applyFilterFields(w *host.Window) {
	var list []widget.ColumnFilter
	if v := d.teamFilter.Value; v != "" {
		list = append(list, widget.ColumnFilter{Column: 2, Text: v, Mode: widget.FilterExact, CaseSensitive: d.filterCase})
	}
	if v := d.taskFilter.Value; v != "" {
		list = append(list, widget.ColumnFilter{Column: 4, Text: v, Mode: widget.FilterContains, CaseSensitive: d.filterCase})
	}
	set, err := widget.CompileColumnFilters(list)
	if err != nil {
		d.feedback.Toast(w, err.Error(), true)
		return
	}
	d.filters = set
	d.touchSource()
	d.rebuildView()
	d.list.Offset = 0
	d.list.Selected = 0
	d.list.RevalidateCells(d.rows(), d.rowCount(), d.cols)
	if set.Empty() {
		d.info = fmt.Sprintf("列筛选已清空 · 显示全部 %d 行", d.rowCount())
	} else {
		d.info = fmt.Sprintf("列筛选 %d 项（AND）：显示 %d / %d 行", set.Len(), d.view.Count(), d.total())
	}
	w.Invalidate()
}

func (d *desk) clearFilterFields(w *host.Window) {
	d.teamFilter.Value = ""
	d.taskFilter.Value = ""
	d.applyFilterFields(w)
}

func (d *desk) batchFailure(w *host.Window, prefix string, err error) {
	if w == nil {
		return
	}
	msg := prefix + ": " + err.Error()
	d.info = msg
	d.feedback.Toast(w, msg, true)
	w.Invalidate()
}

func (d *desk) pasteFromClipboard(w *host.Window) {
	if w == nil {
		return
	}
	if !d.cellMode || d.list.CellSelection == nil {
		d.feedback.Toast(w, "请先切换到单元格模式并框选起始单元格", true)
		return
	}
	req, err := d.batch.Capture(&d.list, d.batchRows(), d.rowCount(), d.cols)
	if err != nil {
		d.batchFailure(w, "粘贴被拒绝", err)
		return
	}
	gen := d.requestGen
	if err := readTableClipboard(w, func(text string, readErr error) {
		select {
		case <-w.Done():
			return
		default:
		}
		if readErr != nil {
			d.batchFailure(w, "读取剪贴板失败", readErr)
			return
		}
		if gen != d.requestGen {
			d.batchFailure(w, "粘贴请求已过期", errors.New("视图、列或数据已变化"))
			return
		}
		res, err := d.batch.ApplyPaste(&d.list, d.batchRows(), d.rowCount(), d.cols, req, text)
		if err != nil {
			d.batchFailure(w, "粘贴失败", err)
			return
		}
		d.afterBatch(w, res, "已粘贴")
	}); err != nil {
		d.batchFailure(w, "粘贴失败", err)
	}
}

func (d *desk) fillFromClipboard(w *host.Window) {
	if w == nil {
		return
	}
	if !d.cellMode || d.list.CellSelection == nil {
		d.feedback.Toast(w, "请先切换到单元格模式并框选要填充的矩形", true)
		return
	}
	req, err := d.batch.Capture(&d.list, d.batchRows(), d.rowCount(), d.cols)
	if err != nil {
		d.batchFailure(w, "填充被拒绝", err)
		return
	}
	gen := d.requestGen
	if err := readTableClipboard(w, func(text string, readErr error) {
		select {
		case <-w.Done():
			return
		default:
		}
		if readErr != nil {
			d.batchFailure(w, "读取剪贴板失败", readErr)
			return
		}
		if gen != d.requestGen {
			d.batchFailure(w, "填充请求已过期", errors.New("视图、列或数据已变化"))
			return
		}
		res, err := d.batch.ApplyFill(&d.list, d.batchRows(), d.rowCount(), d.cols, req, text)
		if err != nil {
			d.batchFailure(w, "填充失败", err)
			return
		}
		d.afterBatch(w, res, "已填充")
	}); err != nil {
		d.batchFailure(w, "填充失败", err)
	}
}

func (d *desk) afterBatch(w *host.Window, res widget.TableBatchResult, prefix string) {
	// Editing a filtered column can change membership; rebuild from
	// TableView.ResetFiltered outside Draw and revalidate stable-key state.
	d.rebuildView()
	d.list.RevalidateCells(d.rows(), d.rowCount(), d.cols)
	d.info = fmt.Sprintf("%s %d 格（版本 %d）· 撤销 %d / 重做 %d · 历史 %d B",
		prefix, res.Applied, res.Version, d.history.UndoSteps(), d.history.RedoSteps(), d.history.Bytes())
	d.feedback.Toast(w, prefix, false)
	w.Invalidate()
}

func (d *desk) undoLastBatch(w *host.Window) {
	if w == nil || !d.cellMode || d.list.CellSelection == nil {
		if w != nil {
			d.feedback.Toast(w, "请先切换到单元格模式", true)
		}
		return
	}
	res, err := d.batch.Undo(&d.list, d.batchRows(), d.rowCount(), d.cols)
	if err != nil {
		d.batchFailure(w, "撤销失败", err)
		return
	}
	d.afterBatch(w, res, "已撤销")
}

func (d *desk) redoLastBatch(w *host.Window) {
	if w == nil || !d.cellMode || d.list.CellSelection == nil {
		if w != nil {
			d.feedback.Toast(w, "请先切换到单元格模式", true)
		}
		return
	}
	res, err := d.batch.Redo(&d.list, d.batchRows(), d.rowCount(), d.cols)
	if err != nil {
		d.batchFailure(w, "重做失败", err)
		return
	}
	d.afterBatch(w, res, "已重做")
}

func (d *desk) saveLayoutSnapshot(w *host.Window) {
	layout := d.list.SaveLayout(d.cols)
	raw, err := json.Marshal(layout)
	if err != nil {
		d.batchFailure(w, "保存布局失败", err)
		return
	}
	d.savedLayout = string(raw)
	d.layoutSaved = true
	d.info = "列布局已保存（仅顺序/宽度/隐藏/冻结/排序，不含筛选词）"
	if w != nil {
		d.feedback.Toast(w, "布局已保存", false)
		w.Invalidate()
	}
}

func (d *desk) restoreLayoutSnapshot(w *host.Window) {
	if !d.layoutSaved {
		if w != nil {
			d.feedback.Toast(w, "还没有已保存的布局", true)
		}
		return
	}
	var layout widget.TableLayout
	if err := json.Unmarshal([]byte(d.savedLayout), &layout); err != nil {
		d.batchFailure(w, "恢复布局失败", err)
		return
	}
	if err := d.list.RestoreLayout(d.batchRows(), d.rowCount(), d.cols, layout); err != nil {
		d.batchFailure(w, "恢复布局失败", err)
		return
	}
	d.reverse = layout.SortKey == 1 && layout.SortDir < 0
	d.touchSource()
	d.rebuildView()
	d.list.RevalidateCells(d.rows(), d.rowCount(), d.cols)
	d.info = "列布局已恢复"
	if w != nil {
		d.feedback.Toast(w, "布局已恢复", false)
		w.Invalidate()
	}
}

func (d *desk) activateP29(w *host.Window, c host.CommandID) bool {
	switch c {
	case pasteCells:
		d.pasteFromClipboard(w)
	case fillCells:
		d.fillFromClipboard(w)
	case undoCells:
		d.undoLastBatch(w)
	case redoCells:
		d.redoLastBatch(w)
	case applyFilters:
		d.applyFilterFields(w)
	case clearFilters:
		d.clearFilterFields(w)
	case filterCaseCmd:
		d.filterCase = !d.filterCase
		d.applyFilterFields(w)
	case saveLayout:
		d.saveLayoutSnapshot(w)
	case restoreLayout:
		d.restoreLayoutSnapshot(w)
	default:
		return false
	}
	return true
}

func (d *desk) contextP29(w *host.Window) []widget.MenuItem {
	items := []widget.MenuItem{}
	if d.cellMode {
		items = append(items,
			widget.MenuItem{Command: pasteCells, Label: "粘贴 TSV（剪贴板）"},
			widget.MenuItem{Command: fillCells, Label: "填充选区（剪贴板）"},
			widget.MenuItem{Command: undoCells, Label: "撤销", Disabled: !d.history.CanUndo()},
			widget.MenuItem{Command: redoCells, Label: "重做", Disabled: !d.history.CanRedo()},
		)
	}
	items = append(items,
		widget.MenuItem{Command: saveLayout, Label: "保存列布局"},
		widget.MenuItem{Command: restoreLayout, Label: "恢复列布局", Disabled: !d.layoutSaved},
	)
	return items
}

func (d *desk) validateCellEditValue(col uint64, text string) error {
	if col < 2 || col > 4 {
		return errors.New("该列不可编辑")
	}
	if utf8.RuneCountInString(text) > 80 {
		return errors.New("单元格内容不能超过 80 个字符")
	}
	if col == 3 && text != "待处理" && text != "已完成" {
		return errors.New("状态只能是“待处理”或“已完成”")
	}
	if col == 2 && strings.TrimSpace(text) == "" {
		return errors.New("所属团队不能为空")
	}
	return nil
}

// TableVersion/ApplyTableBatch make desk the example atomic batch source.
// ApplyTableBatch validates business rules, version and every expected old
// value before changing anything; version increments only after success.
func (d *desk) TableVersion() uint64 { return d.version }

func (d *desk) ApplyTableBatch(version uint64, edits []widget.TableBatchEdit) error {
	if version != d.version {
		return widget.ErrBatchStale
	}
	type pendingChange struct {
		key   cellKey
		value string
	}
	seen := make(map[cellKey]bool, len(edits))
	changes := make([]pendingChange, 0, len(edits))
	for _, e := range edits {
		target := widget.CellTarget{Row: e.Row, Column: e.Column}
		if e.Row == 0 || e.Column == 0 {
			return &widget.TableBatchError{
				Err: widget.ErrBatchConflict, Target: target, ViewRow: -1, ViewColumn: -1,
				Message: "批量键为空",
			}
		}
		key := cellKey{Row: e.Row, Column: e.Column}
		if seen[key] {
			return &widget.TableBatchError{
				Err: widget.ErrBatchConflict, Target: target, ViewRow: -1, ViewColumn: -1,
				Message: "批量目标重复",
			}
		}
		seen[key] = true
		if err := d.validateCellEditValue(e.Column, e.New); err != nil {
			return &widget.TableBatchError{
				Err: err, Target: target, ViewRow: -1, ViewColumn: -1, Message: "批量校验失败",
			}
		}
		if d.cellValue(e.Row, e.Column) != e.Old {
			return &widget.TableBatchError{
				Err: widget.ErrBatchConflict, Target: target, ViewRow: -1, ViewColumn: -1,
				Message: "批量校验失败：单元格旧值已变化",
			}
		}
		changes = append(changes, pendingChange{key: key, value: e.New})
	}
	if d.edits == nil {
		d.edits = make(map[cellKey]string)
	}
	for _, ch := range changes {
		text := strings.Clone(ch.value)
		if text == record(ch.key.Row, ch.key.Column) {
			delete(d.edits, ch.key)
		} else {
			d.edits[ch.key] = text
		}
	}
	d.version++
	return nil
}

// clearHistory releases per-table undo state on source replacement or close.
func (d *desk) clearHistory() { d.history.Clear() }
