package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

func p29HookClipboard(t *testing.T, fn func(*host.Window, func(string, error)) error) {
	t.Helper()
	old := readTableClipboard
	readTableClipboard = fn
	t.Cleanup(func() { readTableClipboard = old })
}

func p29Draw(t *testing.T, w *host.Window) {
	t.Helper()
	w.Invalidate()
	if w.Snapshot() == nil {
		t.Fatal("snapshot nil")
	}
}

func p29SelectRect(t *testing.T, d *desk, r0, r1 int, c0, c1 uint64) {
	t.Helper()
	cellCenter := func(r int, c uint64) gfx.Point {
		rowKey := d.view.RowKey(r)
		rect, ok := d.list.CellRect(rowKey, c)
		if !ok {
			t.Fatalf("missing cell row index %d key %d col %d (rows=%d)", r, rowKey, c, d.rowCount())
		}
		return gfx.Point{X: (rect.Left + rect.Right) / 2, Y: (rect.Top + rect.Bottom) / 2}
	}
	if !d.list.SelectCellAt(d.rows(), d.rowCount(), cellCenter(r0, c0), false) ||
		!d.list.SelectCellAt(d.rows(), d.rowCount(), cellCenter(r1, c1), true) {
		t.Fatal("cell rectangle selection failed")
	}
}

func p29ColsCopy(cols []widget.Column) []widget.Column {
	return append([]widget.Column(nil), cols...)
}

func TestP29ControlsFiltersLayoutPasteHistoryAndStaleRequests(t *testing.T) {
	d := newDesk()
	origCols := p29ColsCopy(d.cols)
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: "P29 table workflow", Width: 920, Height: 620, Theme: gfx.DefaultTheme(false)}, d)
		if err != nil {
			return err
		}
		defer w.Close()
		p29Draw(t, w)
		d.Activate(w, 0, cellMode)
		p29Draw(t, w)

		// Multi-column AND: team exact + task contains, both empty initially.
		d.teamFilter.Value = "研发组"
		d.taskFilter.Value = "更新服务配置"
		d.Activate(w, 0, applyFilters)
		p29Draw(t, w)
		if d.filters.Len() != 2 || d.view.Count() != 250000 || d.view.CellText(0, 2) != "研发组" ||
			d.view.CellText(0, 4) != "更新服务配置" || d.list.Offset != 0 {
			return errors.New("example multi-column filter mismatch")
		}
		// A conflicting pair is empty; drawing and range operations stay valid.
		d.teamFilter.Value = "设计组"
		d.Activate(w, 0, applyFilters)
		p29Draw(t, w)
		if d.filters.Len() != 2 || d.view.Count() != 0 || d.rowCount() != 0 {
			return errors.New("example empty AND filter mismatch")
		}
		// Case toggle re-applies from fields; clearing restores the virtual source.
		d.teamFilter.Value = "研发组"
		d.Activate(w, 0, applyFilters)
		d.Activate(w, 0, filterCaseCmd)
		p29Draw(t, w)
		if !d.filterCase || d.view.Count() != 250000 {
			return errors.New("example case filter toggle mismatch")
		}

		// Save a versioned layout while filters are active: filter words must
		// not leak into the caller-owned layout JSON.
		d.cols = p29ColsCopy(origCols)
		if !widget.MoveColumn(d.cols, 4, 0) {
			return errors.New("move column fixture failed")
		}
		for i := range d.cols {
			d.cols[i].Sort = 0
		}
		d.cols[0].Width = 150
		for i := range d.cols {
			if d.cols[i].Key == 2 {
				d.cols[i].Width = 165
			}
			if d.cols[i].Key == 3 {
				d.cols[i].Hidden = true
			}
			if d.cols[i].Key == 1 {
				d.cols[i].Sort = -1
			}
		}
		d.list.Frozen = 1
		d.Activate(w, 0, saveLayout)
		p29Draw(t, w)
		if !d.layoutSaved || d.savedLayout == "" {
			return errors.New("layout was not saved")
		}
		if strings.Contains(d.savedLayout, "研发组") || strings.Contains(d.savedLayout, "更新服务配置") {
			return errors.New("layout JSON leaked filter words")
		}
		var layout widget.TableLayout
		if err := json.Unmarshal([]byte(d.savedLayout), &layout); err != nil || layout.Version != widget.TableLayoutVersion ||
			layout.Frozen != 1 || layout.SortKey != 1 || layout.SortDir != -1 {
			return errors.New("saved layout JSON mismatch")
		}
		// Mutate columns away, then restore: order/width/hidden/frozen/sort
		// return; active filters remain caller state and still yield 250k rows.
		d.cols = p29ColsCopy(origCols)
		d.list.Frozen = 0
		d.reverse = false
		p29Draw(t, w)
		d.Activate(w, 0, restoreLayout)
		p29Draw(t, w)
		if len(d.cols) != 4 || d.cols[0].Key != 4 || d.cols[0].Width != 150 || d.cols[2].Width != 165 || !d.cols[3].Hidden ||
			d.list.Frozen != 1 || !d.reverse || d.view.Count() != 250000 || d.filters.Len() != 2 {
			return errors.New("restored layout/filter state mismatch")
		}

		// Return to ascending order, then clear filters via command; view
		// returns to the million-row source.
		d.Activate(w, 0, asc)
		d.cols = p29ColsCopy(origCols)
		d.list.Frozen = 0
		p29Draw(t, w)
		if d.reverse || d.rowCount() != 250000 {
			return errors.New("ascending restore fixture mismatch")
		}
		d.Activate(w, 0, clearFilters)
		p29Draw(t, w)
		if !d.filters.Empty() || d.teamFilter.Value != "" || d.taskFilter.Value != "" || d.rowCount() != d.total() || d.rowCount() != 1000000 {
			return errors.New("clear filters did not restore source")
		}

		// Paste a 2x2 rectangle from synthetic async clipboard text. The hook
		// calls the same Window.ReadText callback contract without system clipboard.
		p29HookClipboard(t, func(_ *host.Window, done func(string, error)) error {
			done("粘贴甲\t待处理\r\n粘贴乙\t已完成\r\n", nil)
			return nil
		})
		p29Draw(t, w)
		p29SelectRect(t, d, 0, 1, 2, 3)
		d.Activate(w, 0, pasteCells)
		p29Draw(t, w)
		if d.cellValue(1, 2) != "粘贴甲" || d.cellValue(1, 3) != "待处理" ||
			d.cellValue(2, 2) != "粘贴乙" || d.cellValue(2, 3) != "已完成" || d.history.UndoSteps() != 1 ||
			!strings.Contains(d.info, "已粘贴 4 格") {
			return errors.New("example paste state mismatch")
		}
		if ar, ac := d.cells.Anchor(); ar != 1 || ac != 2 {
			return errors.New("example paste selection anchor mismatch")
		}
		if er, ec := d.cells.Endpoint(); er != 2 || ec != 3 {
			return errors.New("example paste selection endpoint mismatch")
		}
		// Ctrl+Z/Y and toolbar undo path share history; native edit focus is
		// not active here so the view handles them.
		if !d.Key(w, host.KeyEvent{Key: 'Z', Ctrl: true}) {
			return errors.New("Ctrl+Z not handled")
		}
		p29Draw(t, w)
		if d.cellValue(1, 2) != record(1, 2) || d.cellValue(2, 2) != record(2, 2) ||
			d.history.UndoSteps() != 0 || d.history.RedoSteps() != 1 {
			return errors.New("Ctrl+Z did not undo paste")
		}
		if !d.Key(w, host.KeyEvent{Key: 'Y', Ctrl: true}) {
			return errors.New("Ctrl+Y not handled")
		}
		p29Draw(t, w)
		if d.cellValue(1, 2) != "粘贴甲" || d.history.UndoSteps() != 1 || d.history.RedoSteps() != 0 {
			return errors.New("Ctrl+Y did not redo paste")
		}

		// Fill a single editable column rectangle with one value.
		p29HookClipboard(t, func(_ *host.Window, done func(string, error)) error {
			done("批量填值", nil)
			return nil
		})
		p29SelectRect(t, d, 2, 3, 2, 2)
		d.Activate(w, 0, fillCells)
		p29Draw(t, w)
		if d.cellValue(3, 2) != "批量填值" || d.cellValue(4, 2) != "批量填值" || d.history.UndoSteps() != 2 {
			return errors.New("example fill state mismatch")
		}
		d.Activate(w, 0, undoCells)
		p29Draw(t, w)
		if d.cellValue(3, 2) != record(3, 2) || d.history.UndoSteps() != 1 || d.history.RedoSteps() != 1 {
			return errors.New("toolbar undo fill mismatch")
		}
		d.Activate(w, 0, redoCells)
		p29Draw(t, w)
		if d.cellValue(3, 2) != "批量填值" || d.history.UndoSteps() != 2 || d.history.RedoSteps() != 0 {
			return errors.New("toolbar redo fill mismatch")
		}

		// Invalid business value in the middle cell rejects the entire batch:
		// zero writes, history/selection unchanged, error keeps first target.
		p29HookClipboard(t, func(_ *host.Window, done func(string, error)) error {
			done("研发组\t非法状态\r\n测试组\t已完成\r\n", nil)
			return nil
		})
		p29SelectRect(t, d, 0, 1, 2, 3)
		beforeA, beforeB, beforeC := d.cellValue(1, 2), d.cellValue(1, 3), d.cellValue(2, 2)
		beforeAnchorRow, beforeAnchorCol := d.cells.Anchor()
		beforeEndRow, beforeEndCol := d.cells.Endpoint()
		d.Activate(w, 0, pasteCells)
		p29Draw(t, w)
		if d.cellValue(1, 2) != beforeA || d.cellValue(1, 3) != beforeB || d.cellValue(2, 2) != beforeC ||
			d.history.UndoSteps() != 2 || d.history.RedoSteps() != 0 || !strings.Contains(d.info, "粘贴失败") ||
			!strings.Contains(d.info, "状态只能") {
			return errors.New("invalid business batch was not atomically rejected")
		}
		afterAnchorRow, afterAnchorCol := d.cells.Anchor()
		afterEndRow, afterEndCol := d.cells.Endpoint()
		if afterAnchorRow != beforeAnchorRow || afterEndRow != beforeEndRow ||
			afterAnchorCol != beforeAnchorCol || afterEndCol != beforeEndCol {
			return errors.New("rejected batch changed selection")
		}

		// Async request captured before a view change is rejected when its
		// synthetic callback finally arrives.
		var pending func(string, error)
		p29HookClipboard(t, func(_ *host.Window, done func(string, error)) error {
			pending = done
			return nil
		})
		p29SelectRect(t, d, 0, 0, 2, 2)
		before := d.cellValue(1, 2)
		steps := d.history.UndoSteps()
		d.Activate(w, 0, pasteCells)
		if pending == nil {
			return errors.New("paste did not request clipboard text")
		}
		// Descending sort changes the view rows, invalidating the captured target.
		d.Activate(w, 0, desc)
		p29Draw(t, w)
		pending("过期写入", nil)
		p29Draw(t, w)
		if d.cellValue(1, 2) != before || d.history.UndoSteps() != steps || !strings.Contains(d.info, "过期") {
			return errors.New("stale async paste executed")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestP29ControlsStalePasteAfterWindowCloseIsIgnored(t *testing.T) {
	d := newDesk()
	var pending func(string, error)
	old := readTableClipboard
	readTableClipboard = func(_ *host.Window, done func(string, error)) error {
		pending = done
		return nil
	}
	defer func() { readTableClipboard = old }()
	var before string
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: "P29 stale close", Width: 920, Height: 620, Theme: gfx.DefaultTheme(false)}, d)
		if err != nil {
			return err
		}
		p29Draw(t, w)
		d.Activate(w, 0, cellMode)
		p29Draw(t, w)
		p29SelectRect(t, d, 0, 0, 2, 2)
		before = d.cellValue(1, 2)
		d.Activate(w, 0, pasteCells)
		if pending == nil {
			return errors.New("paste did not request clipboard text")
		}
		w.Close()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// The callback captured before close must return without touching cells or
	// history; it selects on the closed window's Done channel first.
	pending("窗口关闭后过期", nil)
	if d.cellValue(1, 2) != before || d.history.UndoSteps() != 0 || d.history.Bytes() != 0 {
		t.Fatalf("closed-window callback applied: cell=%q before=%q steps=%d", d.cellValue(1, 2), before, d.history.UndoSteps())
	}
}

func TestP29ControlsExportMatchesFilteredSelection(t *testing.T) {
	d := newDesk()
	d.compact = true
	d.reverse = true
	var err error
	d.filters, err = widget.CompileColumnFilters([]widget.ColumnFilter{{Column: 2, Text: teams[0], Mode: widget.FilterExact}})
	if err != nil {
		t.Fatal(err)
	}
	d.rebuildView()
	s := d.exportSnapshot()
	if d.rowCount() != 250 || s.total != d.rowCount() {
		t.Fatalf("export includes filtered rows: %d, want %d", s.total, d.rowCount())
	}
	for i := 0; i < d.rowCount(); i++ {
		if s.RowKey(i) != d.rows().RowKey(i) {
			t.Fatalf("wrong key at %d", i)
		}
	}
	key := s.RowKey(0)
	d.filters.Clear()
	d.rebuildView()
	if s.RowKey(0) != key {
		t.Fatal("snapshot mutated with live view")
	}
}
