package widget

import (
	"errors"
	"strings"
	"testing"
	"unsafe"
)

func p29BatchCols() []Column {
	return []Column{
		{Key: 1, Label: "编号", Width: 80},
		{Key: 2, Label: "名称", Width: 100},
		{Key: 3, Label: "状态", Width: 90},
		{Key: 4, Label: "备注", Width: 120},
	}
}

func p29BatchGrid() *p29Grid {
	return p29NewGrid([]uint64{101, 102, 103, 104}, map[uint64]map[uint64]string{
		101: {1: "T101", 2: "旧A", 3: "待处理", 4: "原备注1"},
		102: {1: "T102", 2: "旧B", 3: "已完成", 4: "原备注2"},
		103: {1: "T103", 2: "旧C", 3: "待处理", 4: "原备注3"},
		104: {1: "T104", 2: "旧D", 3: "已完成", 4: "原备注4"},
	})
}

type p29BatchFixture struct {
	grid          *p29Grid
	cols          []Column
	table         Table
	sel           CellSelection
	editor        CellEditor
	batch         TableBatchEditor
	history       TableHistory
	singleApplies int
}

func newP29BatchFixture() *p29BatchFixture {
	f := &p29BatchFixture{grid: p29BatchGrid(), cols: p29BatchCols()}
	f.table.CellSelection = &f.sel
	f.table.Editor = &f.editor
	f.editor.Editable = func(_, col uint64) bool { return col >= 2 && col <= 4 }
	f.editor.Apply = func(CellTarget, string) error {
		f.singleApplies++
		return errors.New("single-cell Apply must not be used by batch")
	}
	f.batch = TableBatchEditor{History: &f.history}
	return f
}

func (f *p29BatchFixture) selectCell(rowIdx int, col uint64) {
	f.sel.setCell(f.grid.keys[rowIdx], col, rowIdx)
}

func (f *p29BatchFixture) selectRect(r0, r1 int, c0, c1 uint64) {
	f.sel.setCell(f.grid.keys[r0], c0, r0)
	f.sel.extendCell(f.grid.keys[r1], c1, r1)
}

func (f *p29BatchFixture) gridCell(row, col uint64) string {
	return f.grid.text[row][col]
}

func p29WantBatchError(t *testing.T, err, want error, target CellTarget, viewRow, viewCol int) *TableBatchError {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err=%v want errors.Is(%v)", err, want)
	}
	var be *TableBatchError
	if !errors.As(err, &be) || be == nil {
		t.Fatalf("error %v is not *TableBatchError", err)
	}
	if be.Target != target || be.ViewRow != viewRow || be.ViewColumn != viewCol {
		t.Fatalf("batch error context target=%+v view=%d/%d want target=%+v view=%d/%d (err=%v)",
			be.Target, be.ViewRow, be.ViewColumn, target, viewRow, viewCol, err)
	}
	return be
}

func TestP29BatchPasteFillUndoRedoAndSelection(t *testing.T) {
	f := newP29BatchFixture()
	f.selectCell(0, 2)
	text := "\"多行\r\n文本\"\t\"含\t制表符\"\r\n\"引号\"\"值\"\t\r\n"
	res, err := f.batch.PasteTSV(&f.table, f.grid, len(f.grid.keys), f.cols, text)
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 4 || res.Version != 2 || f.grid.batchCalls != 1 || f.grid.batchEdits != 4 || f.singleApplies != 0 {
		t.Fatalf("paste result=%+v calls=%d edits=%d single=%d", res, f.grid.batchCalls, f.grid.batchEdits, f.singleApplies)
	}
	wantPaste := map[CellTarget]string{
		{101, 2}: "多行\r\n文本", {101, 3}: "含\t制表符", {102, 2}: "引号\"值", {102, 3}: "",
	}
	for target, want := range wantPaste {
		if got := f.gridCell(target.Row, target.Column); got != want {
			t.Fatalf("paste cell %+v=%q want %q", target, got, want)
		}
	}
	wantRecorded := []TableBatchEdit{
		{101, 2, "旧A", "多行\r\n文本"}, {101, 3, "待处理", "含\t制表符"},
		{102, 2, "旧B", "引号\"值"}, {102, 3, "已完成", ""},
	}
	if len(f.grid.recorded) != len(wantRecorded) {
		t.Fatalf("recorded edits=%+v", f.grid.recorded)
	}
	for i, want := range wantRecorded {
		if f.grid.recorded[i] != want {
			t.Fatalf("recorded[%d]=%+v want %+v", i, f.grid.recorded[i], want)
		}
	}
	// Paste anchors at selection top-left and selects the pasted rectangle.
	if ar, ac := f.sel.Anchor(); ar != 101 || ac != 2 {
		t.Fatalf("selection anchor=%d/%d", ar, ac)
	}
	if er, ec := f.sel.Endpoint(); er != 102 || ec != 3 {
		t.Fatalf("selection endpoint=%d/%d", er, ec)
	}
	if f.history.UndoSteps() != 1 || f.history.RedoSteps() != 0 || f.history.Bytes() <= 0 ||
		len(f.history.undo) != 1 || f.history.undo[0].Version != 1 {
		t.Fatalf("history after paste steps=%d/%d bytes=%d entries=%+v",
			f.history.UndoSteps(), f.history.RedoSteps(), f.history.Bytes(), f.history.undo)
	}

	// Fill a 2x3 rectangle and verify one atomic batch call.
	f.selectRect(2, 3, 2, 4)
	res, err = f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "统一填值")
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 6 || res.Version != 3 || f.grid.batchCalls != 2 || f.singleApplies != 0 {
		t.Fatalf("fill result=%+v calls=%d single=%d", res, f.grid.batchCalls, f.singleApplies)
	}
	for _, row := range []uint64{103, 104} {
		for _, col := range []uint64{2, 3, 4} {
			if got := f.gridCell(row, col); got != "统一填值" {
				t.Fatalf("fill cell %d/%d=%q", row, col, got)
			}
		}
	}
	if f.gridCell(101, 4) != "原备注1" || f.gridCell(104, 1) != "T104" {
		t.Fatal("fill touched cells outside selection")
	}
	if ar, ac := f.sel.Anchor(); ar != 103 || ac != 2 {
		t.Fatalf("fill changed anchor=%d/%d", ar, ac)
	}
	if er, ec := f.sel.Endpoint(); er != 104 || ec != 4 {
		t.Fatalf("fill changed endpoint=%d/%d", er, ec)
	}
	if f.history.UndoSteps() != 2 || f.history.Bytes() <= 0 {
		t.Fatalf("history after fill steps=%d bytes=%d", f.history.UndoSteps(), f.history.Bytes())
	}

	// Undo fill, then paste; selection stays stable and each step is one atomic commit.
	res, err = f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols)
	if err != nil || res.Applied != 6 || res.Version != 4 || f.grid.batchCalls != 3 {
		t.Fatalf("undo fill res=%+v err=%v calls=%d", res, err, f.grid.batchCalls)
	}
	for _, row := range []uint64{103, 104} {
		for _, col := range []uint64{2, 3, 4} {
			want := p29BatchGrid().text[row][col]
			if got := f.gridCell(row, col); got != want {
				t.Fatalf("undo fill cell %d/%d=%q want %q", row, col, got, want)
			}
		}
	}
	if f.history.UndoSteps() != 1 || f.history.RedoSteps() != 1 {
		t.Fatalf("history after undo fill=%d/%d", f.history.UndoSteps(), f.history.RedoSteps())
	}
	res, err = f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols)
	if err != nil || res.Applied != 4 || res.Version != 5 || f.grid.batchCalls != 4 {
		t.Fatalf("undo paste res=%+v err=%v calls=%d", res, err, f.grid.batchCalls)
	}
	for target := range wantPaste {
		want := p29BatchGrid().text[target.Row][target.Column]
		if got := f.gridCell(target.Row, target.Column); got != want {
			t.Fatalf("undo paste cell %+v=%q want %q", target, got, want)
		}
	}
	if f.history.UndoSteps() != 0 || f.history.RedoSteps() != 2 {
		t.Fatalf("history after undo paste=%d/%d", f.history.UndoSteps(), f.history.RedoSteps())
	}
	// No more undo: cursor and cells unchanged.
	if res, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); !errors.Is(err, ErrBatchNoUndo) || res.Applied != 0 || f.grid.batchCalls != 4 {
		t.Fatalf("empty undo res=%+v err=%v calls=%d", res, err, f.grid.batchCalls)
	}
	var be *TableBatchError
	if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); !errors.As(err, &be) || be.ViewRow != -1 || be.ViewColumn != -1 {
		t.Fatalf("empty undo context=%+v", be)
	}

	// Redo paste then fill.
	res, err = f.batch.Redo(&f.table, f.grid, len(f.grid.keys), f.cols)
	if err != nil || res.Applied != 4 || res.Version != 6 || f.grid.batchCalls != 5 {
		t.Fatalf("redo paste res=%+v err=%v calls=%d", res, err, f.grid.batchCalls)
	}
	for target, want := range wantPaste {
		if got := f.gridCell(target.Row, target.Column); got != want {
			t.Fatalf("redo paste %+v=%q want %q", target, got, want)
		}
	}
	res, err = f.batch.Redo(&f.table, f.grid, len(f.grid.keys), f.cols)
	if err != nil || res.Applied != 6 || res.Version != 7 || f.grid.batchCalls != 6 {
		t.Fatalf("redo fill res=%+v err=%v calls=%d", res, err, f.grid.batchCalls)
	}
	if f.history.UndoSteps() != 2 || f.history.RedoSteps() != 0 {
		t.Fatalf("history after redo=%d/%d", f.history.UndoSteps(), f.history.RedoSteps())
	}
	if _, err := f.batch.Redo(&f.table, f.grid, len(f.grid.keys), f.cols); !errors.Is(err, ErrBatchNoRedo) || f.grid.batchCalls != 6 {
		t.Fatalf("empty redo err=%v calls=%d", err, f.grid.batchCalls)
	}

	// A new commit clears redo. Undo the fill first, then fill one cell.
	if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); err != nil {
		t.Fatal(err)
	}
	if f.history.RedoSteps() != 1 {
		t.Fatal("redo fixture missing")
	}
	f.selectCell(0, 4)
	res, err = f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "新提交")
	if err != nil || res.Applied != 1 || f.grid.batchCalls != 8 {
		t.Fatalf("new commit res=%+v err=%v calls=%d", res, err, f.grid.batchCalls)
	}
	if f.history.RedoSteps() != 0 || f.history.UndoSteps() != 2 {
		t.Fatalf("new commit did not clear redo/keep undo: %d/%d", f.history.UndoSteps(), f.history.RedoSteps())
	}
	if _, err := f.batch.Redo(&f.table, f.grid, len(f.grid.keys), f.cols); !errors.Is(err, ErrBatchNoRedo) || f.grid.batchCalls != 8 {
		t.Fatalf("redo survived new commit: %v calls=%d", err, f.grid.batchCalls)
	}
	if f.gridCell(101, 4) != "新提交" {
		t.Fatal("new commit cell missing")
	}
	if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); err != nil || f.gridCell(101, 4) != "原备注1" {
		t.Fatalf("undo new commit err=%v cell=%q", err, f.gridCell(101, 4))
	}

	// Empty fill value is legal and preserved as an explicit empty string.
	f.selectCell(3, 4)
	if res, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, ""); err != nil || res.Applied != 1 {
		t.Fatalf("empty fill res=%+v err=%v", res, err)
	}
	if f.gridCell(104, 4) != "" {
		t.Fatalf("empty fill cell=%q", f.gridCell(104, 4))
	}
	if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); err != nil || f.gridCell(104, 4) != "原备注4" {
		t.Fatalf("undo empty fill err=%v cell=%q", err, f.gridCell(104, 4))
	}
	if f.singleApplies != 0 {
		t.Fatalf("batch used single-cell Apply %d times", f.singleApplies)
	}
}

func TestP29BatchRejectsMiddleCellZeroWritesBoundsLimitsAndUnsupported(t *testing.T) {
	text := "a\tb\nc\td\n"

	t.Run("read-only middle cell first error zero writes", func(t *testing.T) {
		f := newP29BatchFixture()
		f.editor.Editable = func(row, col uint64) bool {
			return col >= 2 && col <= 4 && !(row == 102 && col == 3)
		}
		f.selectRect(0, 1, 2, 3)
		beforeSel := f.sel
		res, err := f.batch.PasteTSV(&f.table, f.grid, len(f.grid.keys), f.cols, text)
		p29WantBatchError(t, err, ErrBatchReadOnly, CellTarget{Row: 102, Column: 3}, 1, 2)
		if res.Applied != 0 || f.grid.batchCalls != 0 || len(f.grid.recorded) != 0 ||
			f.history.UndoSteps() != 0 || f.history.RedoSteps() != 0 || f.history.Bytes() != 0 || f.singleApplies != 0 {
			t.Fatalf("rejected paste wrote state: res=%+v calls=%d rec=%v hist=%d/%d/%d single=%d",
				res, f.grid.batchCalls, f.grid.recorded, f.history.UndoSteps(), f.history.RedoSteps(), f.history.Bytes(), f.singleApplies)
		}
		if f.gridCell(101, 2) != "旧A" || f.gridCell(102, 3) != "已完成" || f.gridCell(101, 3) != "待处理" {
			t.Fatal("rejected paste mutated cells")
		}
		if selKeys(f.sel) == nil || !equalSelKeys(f.sel, beforeSel) {
			t.Fatal("rejected paste mutated selection")
		}
	})

	t.Run("out of bounds columns and rows", func(t *testing.T) {
		f := newP29BatchFixture()
		f.selectCell(3, 4) // last row, last visible column
		_, err := f.batch.PasteTSV(&f.table, f.grid, len(f.grid.keys), f.cols, text)
		p29WantBatchError(t, err, ErrBatchOutOfBounds, CellTarget{Row: 104, Column: 0}, 3, 4)
		if f.grid.batchCalls != 0 || f.history.UndoSteps() != 0 {
			t.Fatal("column overflow committed")
		}
		f = newP29BatchFixture()
		f.selectCell(3, 2)
		_, err = f.batch.PasteTSV(&f.table, f.grid, len(f.grid.keys), f.cols, "x\r\ny\r\n")
		p29WantBatchError(t, err, ErrBatchOutOfBounds, CellTarget{Row: 0, Column: 2}, 4, 1)
		if f.grid.batchCalls != 0 || f.gridCell(104, 2) != "旧D" {
			t.Fatal("row overflow committed")
		}
	})

	t.Run("limits and parse errors before writes", func(t *testing.T) {
		f := newP29BatchFixture()
		f.selectRect(2, 3, 2, 4) // 2 rows x 3 cols = 6 cells
		f.batch.Limits = TableTextLimits{MaxCells: 5}
		_, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "x")
		p29WantBatchError(t, err, ErrBatchLimit, CellTarget{Row: 103, Column: 2}, 2, 1)
		if f.grid.batchCalls != 0 {
			t.Fatal("cell limit committed")
		}
		f = newP29BatchFixture()
		f.selectCell(0, 2)
		f.batch.Limits = TableTextLimits{MaxBytes: 2}
		_, err = f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "long")
		p29WantBatchError(t, err, ErrBatchLimit, CellTarget{Row: 101, Column: 2}, 0, 1)
		if f.grid.batchCalls != 0 {
			t.Fatal("byte limit committed")
		}
		f = newP29BatchFixture()
		f.selectCell(0, 2)
		f.batch.Limits = TableTextLimits{MaxRows: 1}
		_, err = f.batch.PasteTSV(&f.table, f.grid, len(f.grid.keys), f.cols, "a\nb")
		p29WantBatchError(t, err, ErrTableTSVLimit, CellTarget{Row: 101, Column: 2}, 0, 1)
		if f.grid.batchCalls != 0 {
			t.Fatal("row limit committed")
		}
		f = newP29BatchFixture()
		f.selectCell(0, 2)
		f.batch.Limits = TableTextLimits{MaxCols: 1}
		_, err = f.batch.PasteTSV(&f.table, f.grid, len(f.grid.keys), f.cols, "a\tb")
		p29WantBatchError(t, err, ErrTableTSVLimit, CellTarget{Row: 101, Column: 2}, 0, 1)
		f = newP29BatchFixture()
		f.selectCell(0, 2)
		f.batch.Limits = TableTextLimits{MaxCells: 3}
		_, err = f.batch.PasteTSV(&f.table, f.grid, len(f.grid.keys), f.cols, "a\tb\nc\td")
		p29WantBatchError(t, err, ErrTableTSVLimit, CellTarget{Row: 101, Column: 2}, 0, 1)
		f = newP29BatchFixture()
		f.selectCell(0, 2)
		_, err = f.batch.PasteTSV(&f.table, f.grid, len(f.grid.keys), f.cols, "a\tb\nc")
		p29WantBatchError(t, err, ErrTableTSVRagged, CellTarget{Row: 101, Column: 2}, 0, 1)
		if f.grid.batchCalls != 0 || f.gridCell(101, 2) != "旧A" || f.history.UndoSteps() != 0 {
			t.Fatal("parse failure committed")
		}
	})

	t.Run("missing editor selection or unsupported source", func(t *testing.T) {
		f := newP29BatchFixture()
		f.selectCell(0, 2)
		_, err := f.batch.PasteTSV(&f.table, &p29RowsOnly{f.grid}, len(f.grid.keys), f.cols, "x")
		p29WantBatchError(t, err, ErrBatchUnsupported, CellTarget{}, -1, -1)
		if _, err := f.batch.Capture(&f.table, &p29RowsOnly{f.grid}, len(f.grid.keys), f.cols); !errors.Is(err, ErrBatchUnsupported) ||
			f.grid.batchCalls != 0 || f.history.UndoSteps() != 0 || f.singleApplies != 0 {
			t.Fatalf("unsupported source accepted: %v calls=%d single=%d", err, f.grid.batchCalls, f.singleApplies)
		}
		f = newP29BatchFixture()
		f.selectCell(0, 2)
		f.sel.Clear()
		_, err = f.batch.PasteTSV(&f.table, f.grid, len(f.grid.keys), f.cols, "x")
		p29WantBatchError(t, err, ErrBatchNoSelection, CellTarget{}, -1, -1)
		if _, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "x"); !errors.Is(err, ErrBatchNoSelection) || f.grid.batchCalls != 0 {
			t.Fatalf("no-selection fill err=%v calls=%d", err, f.grid.batchCalls)
		}
		f = newP29BatchFixture()
		f.selectCell(0, 2)
		f.table.Editor = nil
		_, err = f.batch.PasteTSV(&f.table, f.grid, len(f.grid.keys), f.cols, "x")
		p29WantBatchError(t, err, ErrBatchNoEditor, CellTarget{}, -1, -1)
		if f.grid.batchCalls != 0 {
			t.Fatal("nil editor committed")
		}
	})

	t.Run("active cell edit rejects batch without changing draft", func(t *testing.T) {
		f := newP29BatchFixture()
		f.selectCell(0, 2)
		if !f.table.BeginEdit(f.grid, len(f.grid.keys), f.cols, 101, 2) {
			t.Fatal("begin edit fixture failed")
		}
		token := f.table.EditToken()
		_, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "x")
		p29WantBatchError(t, err, ErrBatchEditing, CellTarget{}, -1, -1)
		if !f.table.Editing() || f.table.EditToken() != token {
			t.Fatalf("batch disturbed active edit: editing=%v token=%d want %d", f.table.Editing(), f.table.EditToken(), token)
		}
		if r, c := f.table.EditTarget(); r != 101 || c != 2 {
			t.Fatalf("edit target changed: %d/%d", r, c)
		}
		f.table.CancelEdit()

		f.selectCell(0, 2)
		req, err := f.batch.Capture(&f.table, f.grid, len(f.grid.keys), f.cols)
		if err != nil {
			t.Fatal(err)
		}
		if !f.table.BeginEdit(f.grid, len(f.grid.keys), f.cols, 101, 2) {
			t.Fatal("second begin edit failed")
		}
		_, err = f.batch.ApplyPaste(&f.table, f.grid, len(f.grid.keys), f.cols, req, "x")
		p29WantBatchError(t, err, ErrBatchEditing, CellTarget{Row: 101, Column: 2}, 0, 1)
		if f.grid.batchCalls != 0 || !f.table.Editing() {
			t.Fatalf("captured apply disturbed edit/batch: calls=%d editing=%v", f.grid.batchCalls, f.table.Editing())
		}
		f.table.CancelEdit()
	})

	t.Run("commit failure preserves source selection and history", func(t *testing.T) {
		f := newP29BatchFixture()
		f.selectCell(0, 2)
		beforeSel := f.sel
		sourceErr := errors.New("synthetic storage failure")
		src := &p29BatchErrorSource{p29Grid: f.grid, err: sourceErr}
		res, err := f.batch.Fill(&f.table, src, len(f.grid.keys), f.cols, "新值")
		if !errors.Is(err, sourceErr) {
			t.Fatalf("commit failure not preserved: %v", err)
		}
		p29WantBatchError(t, err, sourceErr, CellTarget{Row: 101, Column: 2}, 0, 1)
		if res.Applied != 0 || src.batchCalls != 1 || f.grid.batchCalls != 1 ||
			f.gridCell(101, 2) != "旧A" || f.history.UndoSteps() != 0 || f.history.Bytes() != 0 || !equalSelKeys(f.sel, beforeSel) {
			t.Fatalf("failed commit state wrong: res=%+v srcCalls=%d calls=%d cell=%q hist=%d/%d sel=%v",
				res, src.batchCalls, f.grid.batchCalls, f.gridCell(101, 2), f.history.UndoSteps(), f.history.Bytes(), selKeys(f.sel))
		}
		// Zero request is rejected without touching the source.
		before := f.grid.batchCalls
		if _, err := f.batch.ApplyPaste(&f.table, f.grid, len(f.grid.keys), f.cols, TableBatchRequest{}, "x"); !errors.Is(err, ErrBatchInvalid) ||
			f.grid.batchCalls != before {
			t.Fatalf("zero request err=%v calls=%d", err, f.grid.batchCalls)
		}
	})
}

func equalSelKeys(a, b CellSelection) bool {
	return a.anchorRow == b.anchorRow && a.activeRow == b.activeRow &&
		a.anchorCol == b.anchorCol && a.activeCol == b.activeCol &&
		a.anchorIndex == b.anchorIndex && a.activeIndex == b.activeIndex
}

func TestP29BatchStaleRequestsAfterViewSourceSelectionAndPermissions(t *testing.T) {
	text := "x\ty\n"
	capture := func(t *testing.T) (*p29BatchFixture, TableBatchRequest) {
		t.Helper()
		f := newP29BatchFixture()
		f.selectCell(0, 2)
		req, err := f.batch.Capture(&f.table, f.grid, len(f.grid.keys), f.cols)
		if err != nil {
			t.Fatal(err)
		}
		return f, req
	}
	assertStale := func(t *testing.T, f *p29BatchFixture, req TableBatchRequest) {
		t.Helper()
		before := f.gridCell(101, 2)
		res, err := f.batch.ApplyPaste(&f.table, f.grid, len(f.grid.keys), f.cols, req, text)
		p29WantBatchError(t, err, ErrBatchStale, CellTarget{Row: 101, Column: 2}, 0, 1)
		if res.Applied != 0 || f.grid.batchCalls != 0 || f.gridCell(101, 2) != before ||
			f.history.UndoSteps() != 0 || f.history.Bytes() != 0 {
			t.Fatalf("stale request applied: res=%+v calls=%d cell=%q hist=%d/%d", res, f.grid.batchCalls, f.gridCell(101, 2), f.history.UndoSteps(), f.history.Bytes())
		}
	}
	t.Run("source version changed", func(t *testing.T) {
		f, req := capture(t)
		f.grid.version++
		assertStale(t, f, req)
	})
	t.Run("selection changed", func(t *testing.T) {
		f, req := capture(t)
		f.sel.extendCell(102, 3, 1)
		assertStale(t, f, req)
	})
	t.Run("column hidden", func(t *testing.T) {
		f, req := capture(t)
		f.cols[2].Hidden = true
		assertStale(t, f, req)
	})
	t.Run("column reordered", func(t *testing.T) {
		f, req := capture(t)
		f.cols[1], f.cols[2] = f.cols[2], f.cols[1]
		assertStale(t, f, req)
	})
	t.Run("column width changed", func(t *testing.T) {
		f, req := capture(t)
		f.cols[1].Width++
		assertStale(t, f, req)
	})
	t.Run("frozen changed", func(t *testing.T) {
		f, req := capture(t)
		f.table.Frozen = 1
		assertStale(t, f, req)
	})
	t.Run("rows reordered", func(t *testing.T) {
		f, req := capture(t)
		f.grid.keys[0], f.grid.keys[1] = f.grid.keys[1], f.grid.keys[0]
		assertStale(t, f, req)
	})
	t.Run("row count changed", func(t *testing.T) {
		f, req := capture(t)
		res, err := f.batch.ApplyPaste(&f.table, f.grid, len(f.grid.keys)-1, f.cols, req, text)
		p29WantBatchError(t, err, ErrBatchStale, CellTarget{Row: 101, Column: 2}, 0, 1)
		if res.Applied != 0 || f.grid.batchCalls != 0 {
			t.Fatal("row-count changed request applied")
		}
	})
	t.Run("source swapped", func(t *testing.T) {
		f, req := capture(t)
		other := p29BatchGrid() // same keys/text/version, different source identity
		res, err := f.batch.ApplyPaste(&f.table, other, len(other.keys), f.cols, req, text)
		p29WantBatchError(t, err, ErrBatchStale, CellTarget{Row: 101, Column: 2}, 0, 1)
		if res.Applied != 0 || other.batchCalls != 0 || f.grid.batchCalls != 0 {
			t.Fatal("source swap accepted stale request")
		}
	})
	t.Run("async fill stale", func(t *testing.T) {
		f, req := capture(t)
		f.grid.version++
		res, err := f.batch.ApplyFill(&f.table, f.grid, len(f.grid.keys), f.cols, req, "填")
		p29WantBatchError(t, err, ErrBatchStale, CellTarget{Row: 101, Column: 2}, 0, 1)
		if res.Applied != 0 || f.grid.batchCalls != 0 {
			t.Fatal("stale fill applied")
		}
	})
	t.Run("permission revoked after capture", func(t *testing.T) {
		f, req := capture(t)
		f.editor.Editable = func(_, col uint64) bool { return col != 2 && col >= 2 && col <= 4 }
		res, err := f.batch.ApplyPaste(&f.table, f.grid, len(f.grid.keys), f.cols, req, text)
		p29WantBatchError(t, err, ErrBatchReadOnly, CellTarget{Row: 101, Column: 2}, 0, 1)
		if res.Applied != 0 || f.grid.batchCalls != 0 || f.gridCell(101, 2) != "旧A" {
			t.Fatal("revoked permission applied")
		}
	})
	t.Run("fill request applies when unchanged", func(t *testing.T) {
		f, req := capture(t)
		res, err := f.batch.ApplyFill(&f.table, f.grid, len(f.grid.keys), f.cols, req, "填值")
		if err != nil || res.Applied != 1 || f.grid.batchCalls != 1 || f.gridCell(101, 2) != "填值" {
			t.Fatalf("valid captured fill failed: res=%+v err=%v calls=%d cell=%q", res, err, f.grid.batchCalls, f.gridCell(101, 2))
		}
		if ar, ac := f.sel.Anchor(); ar != 101 || ac != 2 {
			t.Fatalf("captured fill changed selection=%d/%d", ar, ac)
		}
	})
}

func TestP29HistoryConflictsBoundsCloneAndRelease(t *testing.T) {
	t.Run("undo redo conflicts do not move cursors", func(t *testing.T) {
		f := newP29BatchFixture()
		f.selectCell(0, 2)
		if _, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "V2"); err != nil {
			t.Fatal(err)
		}
		if f.history.UndoSteps() != 1 || f.history.RedoSteps() != 0 || f.history.Bytes() <= 0 || f.history.undo[0].Version != 1 {
			t.Fatalf("history fixture wrong: %+v", f.history)
		}
		// External change to the edited cell makes undo conflict.
		f.grid.text[101][2] = "外部"
		_, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols)
		p29WantBatchError(t, err, ErrBatchConflict, CellTarget{Row: 101, Column: 2}, 0, 1)
		if f.grid.batchCalls != 1 || f.history.UndoSteps() != 1 || f.history.RedoSteps() != 0 || f.gridCell(101, 2) != "外部" {
			t.Fatalf("conflicted undo mutated state: calls=%d hist=%d/%d cell=%q", f.grid.batchCalls, f.history.UndoSteps(), f.history.RedoSteps(), f.gridCell(101, 2))
		}
		f.grid.text[101][2] = "V2"
		if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); err != nil || f.gridCell(101, 2) != "旧A" {
			t.Fatalf("repaired undo failed: err=%v cell=%q", err, f.gridCell(101, 2))
		}
		if f.history.UndoSteps() != 0 || f.history.RedoSteps() != 1 {
			t.Fatalf("undo cursor wrong: %d/%d", f.history.UndoSteps(), f.history.RedoSteps())
		}
		// External change makes redo conflict; cursor/cells unchanged.
		f.grid.text[101][2] = "外部2"
		_, err = f.batch.Redo(&f.table, f.grid, len(f.grid.keys), f.cols)
		p29WantBatchError(t, err, ErrBatchConflict, CellTarget{Row: 101, Column: 2}, 0, 1)
		if f.history.UndoSteps() != 0 || f.history.RedoSteps() != 1 || f.grid.batchCalls != 2 || f.gridCell(101, 2) != "外部2" {
			t.Fatalf("conflicted redo mutated state: hist=%d/%d calls=%d cell=%q", f.history.UndoSteps(), f.history.RedoSteps(), f.grid.batchCalls, f.gridCell(101, 2))
		}
		f.grid.text[101][2] = "旧A"
		if _, err := f.batch.Redo(&f.table, f.grid, len(f.grid.keys), f.cols); err != nil || f.gridCell(101, 2) != "V2" {
			t.Fatalf("repaired redo failed: err=%v cell=%q", err, f.gridCell(101, 2))
		}
		if f.history.UndoSteps() != 1 || f.history.RedoSteps() != 0 || f.grid.batchCalls != 3 {
			t.Fatalf("redo cursor wrong: hist=%d/%d calls=%d", f.history.UndoSteps(), f.history.RedoSteps(), f.grid.batchCalls)
		}
	})

	t.Run("source error during undo leaves cursor and cells untouched", func(t *testing.T) {
		f := newP29BatchFixture()
		f.selectCell(0, 2)
		if _, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "V2"); err != nil {
			t.Fatal(err)
		}
		undoErr := errors.New("synthetic undo storage failure")
		src := &p29BatchErrorSource{p29Grid: f.grid, err: undoErr}
		_, err := f.batch.Undo(&f.table, src, len(f.grid.keys), f.cols)
		p29WantBatchError(t, err, undoErr, CellTarget{Row: 101, Column: 2}, 0, 1)
		if src.batchCalls != 2 || f.grid.batchCalls != 2 || f.history.UndoSteps() != 1 || f.history.RedoSteps() != 0 || f.gridCell(101, 2) != "V2" {
			t.Fatalf("failed undo changed state: calls=%d/%d hist=%d/%d cell=%q", src.batchCalls, f.grid.batchCalls, f.history.UndoSteps(), f.history.RedoSteps(), f.gridCell(101, 2))
		}
	})

	t.Run("new commit clears redo and clear releases history", func(t *testing.T) {
		f := newP29BatchFixture()
		f.selectCell(0, 2)
		if _, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "V1"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); err != nil || f.history.RedoSteps() != 1 {
			t.Fatalf("undo fixture err=%v redo=%d", err, f.history.RedoSteps())
		}
		beforeRedoBytes := f.history.Bytes()
		f.history.ClearRedo()
		if f.history.RedoSteps() != 0 || f.history.Bytes() >= beforeRedoBytes || f.history.UndoSteps() != 0 {
			t.Fatalf("ClearRedo state wrong: steps=%d/%d bytes=%d->%d", f.history.UndoSteps(), f.history.RedoSteps(), beforeRedoBytes, f.history.Bytes())
		}
		if _, err := f.batch.Redo(&f.table, f.grid, len(f.grid.keys), f.cols); !errors.Is(err, ErrBatchNoRedo) {
			t.Fatalf("redo after ClearRedo err=%v", err)
		}
		// Undo then new commit must drop redo.
		if _, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "V1"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); err != nil || f.history.RedoSteps() != 1 {
			t.Fatalf("undo after cleared redo err=%v redo=%d", err, f.history.RedoSteps())
		}
		if _, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "V2"); err != nil {
			t.Fatal(err)
		}
		if f.history.RedoSteps() != 0 || f.history.UndoSteps() != 1 || f.gridCell(101, 2) != "V2" {
			t.Fatalf("new commit did not clear redo: hist=%d/%d cell=%q", f.history.UndoSteps(), f.history.RedoSteps(), f.gridCell(101, 2))
		}
		// Clear releases all stacks; new commit still works.
		f.history.Clear()
		if f.history.UndoSteps() != 0 || f.history.RedoSteps() != 0 || f.history.Bytes() != 0 || f.history.undo != nil || f.history.redo != nil {
			t.Fatalf("Clear left retained history: %+v", f.history)
		}
		if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); !errors.Is(err, ErrBatchNoUndo) {
			t.Fatalf("undo after Clear err=%v", err)
		}
		if _, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "V3"); err != nil || f.gridCell(101, 2) != "V3" || f.history.UndoSteps() != 1 {
			t.Fatalf("fill after Clear err=%v cell=%q steps=%d", err, f.gridCell(101, 2), f.history.UndoSteps())
		}
	})

	t.Run("bounded steps bytes and oversized entry", func(t *testing.T) {
		f := newP29BatchFixture()
		f.selectCell(0, 2)
		f.history.MaxSteps = 2
		for _, v := range []string{"B", "C", "D"} {
			if _, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, v); err != nil {
				t.Fatal(err)
			}
		}
		if f.history.UndoSteps() != 2 || f.history.Bytes() <= 0 {
			t.Fatalf("step bound failed: steps=%d bytes=%d", f.history.UndoSteps(), f.history.Bytes())
		}
		if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); err != nil || f.gridCell(101, 2) != "C" {
			t.Fatalf("undo 1 err=%v cell=%q", err, f.gridCell(101, 2))
		}
		if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); err != nil || f.gridCell(101, 2) != "B" {
			t.Fatalf("undo 2 err=%v cell=%q", err, f.gridCell(101, 2))
		}
		if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); !errors.Is(err, ErrBatchNoUndo) {
			t.Fatalf("oldest record not evicted: %v cell=%q", err, f.gridCell(101, 2))
		}

		f = newP29BatchFixture()
		f.selectCell(0, 2)
		if _, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "B"); err != nil {
			t.Fatal(err)
		}
		size := f.history.Bytes()
		f.history.MaxBytes = int(size)
		if _, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "C"); err != nil {
			t.Fatal(err)
		}
		if f.history.UndoSteps() != 1 || f.history.Bytes() > size || f.history.Bytes() <= 0 {
			t.Fatalf("byte bound failed: steps=%d bytes=%d limit=%d", f.history.UndoSteps(), f.history.Bytes(), size)
		}
		if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); err != nil || f.gridCell(101, 2) != "B" {
			t.Fatalf("byte-trim undo err=%v cell=%q", err, f.gridCell(101, 2))
		}
		if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); !errors.Is(err, ErrBatchNoUndo) {
			t.Fatalf("trimmed byte entry still undoable: %v", err)
		}

		f = newP29BatchFixture()
		f.selectCell(0, 2)
		f.history.MaxBytes = 1
		if _, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "B"); err != nil {
			t.Fatal(err)
		}
		if f.gridCell(101, 2) != "B" || f.history.UndoSteps() != 0 || f.history.Bytes() != 0 {
			t.Fatalf("oversized history handling wrong: cell=%q steps=%d bytes=%d", f.gridCell(101, 2), f.history.UndoSteps(), f.history.Bytes())
		}
		if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); !errors.Is(err, ErrBatchNoUndo) {
			t.Fatalf("oversized commit left undo: %v", err)
		}
	})

	t.Run("history clones cells away from large input and nil history", func(t *testing.T) {
		f := newP29BatchFixture()
		f.selectRect(0, 0, 2, 3)
		large := strings.Repeat("大", 2000) + "\t" + "small"
		offset := strings.Index(large, "small")
		if offset < 0 {
			t.Fatal("fixture offset")
		}
		if _, err := f.batch.PasteTSV(&f.table, f.grid, len(f.grid.keys), f.cols, large); err != nil {
			t.Fatal(err)
		}
		if got := f.gridCell(101, 2); got != strings.Repeat("大", 2000) || f.gridCell(101, 3) != "small" {
			t.Fatalf("large paste cells wrong: first len=%d second=%q", len(f.gridCell(101, 2)), f.gridCell(101, 3))
		}
		inputPtr := unsafe.Add(unsafe.Pointer(unsafe.StringData(large)), offset)
		if unsafe.Pointer(unsafe.StringData(f.gridCell(101, 3))) == inputPtr {
			t.Fatal("source retained large input substring")
		}
		var histNew string
		for _, e := range f.history.undo[len(f.history.undo)-1].Edits {
			if e.Column == 3 {
				histNew = e.New
			}
		}
		if histNew != "small" || unsafe.Pointer(unsafe.StringData(histNew)) == inputPtr {
			t.Fatalf("history retained large input substring: %q", histNew)
		}
		if f.history.Bytes() <= 0 || f.history.Bytes() >= int64(len(large))*2 {
			t.Fatalf("history byte accounting unexpected: %d input=%d", f.history.Bytes(), len(large))
		}

		f = newP29BatchFixture()
		f.batch = TableBatchEditor{} // nil history still commits, but no undo/redo
		f.selectCell(0, 2)
		if res, err := f.batch.Fill(&f.table, f.grid, len(f.grid.keys), f.cols, "B"); err != nil || res.Applied != 1 || f.gridCell(101, 2) != "B" {
			t.Fatalf("nil history fill res=%+v err=%v", res, err)
		}
		if _, err := f.batch.Undo(&f.table, f.grid, len(f.grid.keys), f.cols); !errors.Is(err, ErrBatchNoUndo) {
			t.Fatalf("nil history undo err=%v", err)
		}
		if _, err := f.batch.Redo(&f.table, f.grid, len(f.grid.keys), f.cols); !errors.Is(err, ErrBatchNoRedo) {
			t.Fatalf("nil history redo err=%v", err)
		}
	})
}

type p29UncomparableSource struct {
	*p29Grid
	items []int
}

func TestP29BatchSourceIdentityGuards(t *testing.T) {
	f := newP29BatchFixture()
	f.selectCell(0, 2)
	a, b := p29UncomparableSource{f.grid, nil}, p29UncomparableSource{p29BatchGrid(), nil}
	req, err := f.batch.Capture(&f.table, a, 4, f.cols)
	if err == nil {
		_, err = f.batch.ApplyPaste(&f.table, b, 4, f.cols, req, "stale")
	}
	if err == nil || b.batchCalls != 0 {
		t.Error("ambiguous source identity allowed a write after source replacement")
	}
	var missing *p29Grid
	if _, err = f.batch.Capture(&f.table, missing, 4, f.cols); err == nil {
		t.Error("typed nil must not be editable")
	}
}

func TestP29OverBudgetHistoryDoesNotClonePayload(t *testing.T) {
	h := TableHistory{MaxBytes: 1}
	edits := []TableBatchEdit{{Row: 1, Column: 2, New: "new text", Old: "old text"}}
	if n := testing.AllocsPerRun(20, func() { h.push(1, edits, nil) }); n != 0 {
		t.Fatalf("over-budget history allocated %.0f objects", n)
	}
}
