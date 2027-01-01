package widget

import (
	"errors"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type p29EditViewPage struct {
	t       Table
	sel     CellSelection
	editor  CellEditor
	src     *p29Grid
	view    TableView
	cols    []Column
	cmd     host.CommandID
	applies int
	rects   map[CellTarget]gfx.Rect
}

func newP29EditViewPage() *p29EditViewPage {
	p := &p29EditViewPage{
		src: p29NewGrid([]uint64{10, 20, 30, 40, 50, 60}, map[uint64]map[uint64]string{
			10: {1: "A", 2: "甲", 3: "x1", 4: "m1"},
			20: {1: "B", 2: "乙", 3: "x2", 4: "m2"},
			30: {1: "C", 2: "甲", 3: "x3", 4: "m3"},
			40: {1: "D", 2: "乙", 3: "x4", 4: "m4"},
			50: {1: "E", 2: "甲", 3: "x5", 4: "m5"},
			60: {1: "F", 2: "乙", 3: "x6", 4: "m6"},
		}),
		cols:  p29BatchCols(),
		cmd:   90,
		rects: make(map[CellTarget]gfx.Rect),
	}
	filters, _ := CompileColumnFilters([]ColumnFilter{{Column: 2, Text: "甲", Mode: FilterContains}})
	p.view.ResetFiltered(p.src, len(p.src.keys), filters, nil, nil)
	p.t.CellSelection = &p.sel
	p.t.Editor = &p.editor
	p.editor.Editable = func(_, _ uint64) bool { return true }
	p.editor.Apply = func(target CellTarget, text string) error {
		if p.src == nil {
			return errors.New("no current source")
		}
		p.applies++
		p.src.text[target.Row][target.Column] = text
		p.src.version++
		return nil
	}
	return p
}

func (p *p29EditViewPage) Draw(f *host.Frame) {
	b := gfx.Rect{Left: f.Px(10), Top: f.Bounds.Top + f.Px(8), Right: f.Bounds.Right - f.Px(10), Bottom: f.Bounds.Bottom - f.Px(10)}
	clear(p.rects)
	p.t.PaintCell = func(_ *host.Frame, c TableCell) bool {
		p.rects[CellTarget{Row: c.Row, Column: c.Column}] = c.Rect
		return false
	}
	p.t.Draw(f, f.ID(1), p.cmd, b, p.cols, p.view.Len(), &p.view)
}

func (p *p29EditViewPage) Drag(id host.WidgetID, _ host.CommandID, pt gfx.Point, start bool) bool {
	if p.t.Resize(p.cols, id, pt.X, start) {
		return true
	}
	return p.t.DragCells(&p.view, p.view.Len(), pt, start)
}

func (p *p29EditViewPage) Key(_ *host.Window, ev host.KeyEvent) bool {
	return p.t.Key(&p.view, p.view.Len(), p.cols, ev)
}

func (p *p29EditViewPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func (p *p29EditViewPage) center(key, col uint64) gfx.Point {
	r := p.rects[CellTarget{Row: key, Column: col}]
	return gfx.Point{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2}
}

func TestP29FilteredViewCtrlShiftDragTabAndSameKeySourceSwap(t *testing.T) {
	p := newP29EditViewPage()
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 700, Height: 440}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() {
			w.Invalidate()
			win32.Update(h)
		}
		draw()
		if p.view.Count() != 3 || p.view.Len() != 3 || p.view.RowKey(0) != 10 || p.view.RowKey(2) != 50 {
			return errors.New("filtered selection fixture wrong")
		}
		// Ctrl+A operates on the filtered result only: 3 rows, 4 visible cols.
		if !p.t.Key(&p.view, p.view.Len(), p.cols, host.KeyEvent{Key: 'A', Ctrl: true}) {
			return errors.New("Ctrl+A not handled")
		}
		if rows, cols := p.sel.Size(p.cols); rows != 3 || cols != 4 {
			return errors.New("Ctrl+A selected unfiltered rows")
		}
		// Shift+arrows extend by stable key in filtered view order.
		if !p.t.SelectCellAt(&p.view, p.view.Len(), p.center(10, 2), false) {
			return errors.New("anchor selection failed")
		}
		if !p.t.Key(&p.view, p.view.Len(), p.cols, host.KeyEvent{Key: 40, Shift: true}) ||
			!p.t.Key(&p.view, p.view.Len(), p.cols, host.KeyEvent{Key: 40, Shift: true}) {
			return errors.New("shift down not handled")
		}
		if ar, ac := p.sel.Anchor(); ar != 10 || ac != 2 {
			return errors.New("shift anchor changed")
		}
		if er, ec := p.sel.Endpoint(); er != 50 || ec != 2 {
			return errors.New("shift endpoint did not follow filtered order")
		}
		// Drag from row10/col2 to row50/col4 using the filtered view.
		if !p.t.DragCells(&p.view, p.view.Len(), p.center(10, 2), true) ||
			!p.t.DragCells(&p.view, p.view.Len(), p.center(50, 4), false) {
			return errors.New("filtered drag failed")
		}
		if ar, ac := p.sel.Anchor(); ar != 10 || ac != 2 {
			return errors.New("drag anchor mismatch")
		}
		if er, ec := p.sel.Endpoint(); er != 50 || ec != 4 {
			return errors.New("drag endpoint mismatch")
		}
		// Tab commits the draft through Apply and moves in visible-column order;
		// row keys stay stable. Editing column 2 keeps "甲" membership because
		// the filter is contains-based.
		if !p.t.BeginEdit(&p.view, p.view.Len(), p.cols, 10, 2) {
			return errors.New("begin edit failed")
		}
		draw()
		p.editor.Edit.Value = "新甲"
		if !p.t.TabEdit(w, &p.view, p.view.Len(), p.cols, false) {
			return errors.New("forward Tab failed")
		}
		if p.applies != 1 || p.src.text[10][2] != "新甲" {
			return errors.New("Tab did not commit")
		}
		if r, c := p.t.EditTarget(); r != 10 || c != 3 {
			return errors.New("Tab target not next visible column")
		}
		if !p.t.TabEdit(w, &p.view, p.view.Len(), p.cols, true) {
			return errors.New("back Tab failed")
		}
		if r, c := p.t.EditTarget(); r != 10 || c != 2 {
			return errors.New("back Tab target wrong")
		}
		p.t.CancelEdit()

		// Same-key source replacement: build a new source with the same stable
		// keys (10..60) but different values. ResetFiltered points the view at
		// it; selection/editor revalidate by key, not by old row data.
		if !p.t.SelectCellAt(&p.view, p.view.Len(), p.center(30, 2), false) ||
			!p.t.BeginEdit(&p.view, p.view.Len(), p.cols, 30, 2) {
			return errors.New("pre-swap selection/edit failed")
		}
		other := p29NewGrid([]uint64{10, 20, 30, 40, 50, 60}, map[uint64]map[uint64]string{
			10: {1: "A2", 2: "甲新", 3: "y1", 4: "n1"},
			20: {1: "B2", 2: "乙新", 3: "y2", 4: "n2"},
			30: {1: "C2", 2: "甲新", 3: "y3", 4: "n3"},
			40: {1: "D2", 2: "乙新", 3: "y4", 4: "n4"},
			50: {1: "E2", 2: "甲新", 3: "y5", 4: "n5"},
			60: {1: "F2", 2: "乙新", 3: "y6", 4: "n6"},
		})
		filters, _ := CompileColumnFilters([]ColumnFilter{{Column: 2, Text: "甲", Mode: FilterContains}})
		p.src = other
		p.view.ResetFiltered(other, len(other.keys), filters, nil, nil)
		draw()
		if p.view.Count() != 3 || p.view.RowKey(0) != 10 || p.view.CellText(0, 2) != "甲新" ||
			p.view.CellText(1, 3) != "y3" {
			return errors.New("same-key replacement view mismatch")
		}
		if !p.t.RevalidateCells(&p.view, p.view.Len(), p.cols) {
			return errors.New("revalidate after same-key swap failed")
		}
		if ar, ac := p.sel.Anchor(); ar != 30 || ac != 2 {
			return errors.New("selection lost across same-key swap")
		}
		if r, c := p.t.EditTarget(); r != 30 || c != 2 || !p.t.Editing() {
			return errors.New("editor target lost across same-key swap")
		}
		p.t.CancelEdit()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
