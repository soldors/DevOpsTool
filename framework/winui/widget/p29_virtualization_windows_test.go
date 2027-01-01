package widget

import (
	"errors"
	"runtime"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
)

type p29FilterPage struct {
	t       Table
	src     *millionRows
	view    TableView
	cols    []Column
	total   int
	filters ColumnFilterSet
	visible []TableCell
	page    [2]int
}

func (p *p29FilterPage) Draw(f *host.Frame) {
	b := gfx.Rect{
		Left: f.Px(10), Top: f.Bounds.Top + f.Px(8),
		Right: f.Bounds.Right - f.Px(40), Bottom: f.Bounds.Bottom - f.Px(10),
	}
	p.visible = p.visible[:0]
	p.t.PaintCell = func(_ *host.Frame, c TableCell) bool {
		p.visible = append(p.visible, c)
		return false
	}
	p.t.Draw(f, f.ID(1), 71, b, p.cols, p.view.Len(), &p.view)
}

func (p *p29FilterPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func TestP29MillionRowFilteredViewportAndCellTextCalls(t *testing.T) {
	m := &millionRows{vals: []string{"中文甲", "b", "c,含逗号", "d", "e", "f", "g", "h"}}
	cols := []Column{
		{Key: 1, Label: "一", Width: 90},
		{Key: 2, Label: "二", Width: 90},
		{Key: 3, Label: "隐", Width: 90, Hidden: true},
		{Key: 4, Label: "四", Width: 90},
	}
	filters, err := CompileColumnFilters([]ColumnFilter{{Column: 2, Text: "b", Mode: FilterExact}})
	if err != nil {
		t.Fatal(err)
	}
	p := &p29FilterPage{src: m, cols: cols, total: 1_000_000, filters: filters}
	p.view.ResetFiltered(m, p.total, filters, nil, nil)
	if p.view.Count() != 125_000 || p.view.Len() != 125_000 {
		t.Fatalf("million filter count=%d len=%d", p.view.Count(), p.view.Len())
	}
	// Build a visible page around a non-zero offset; Draw is the only other
	// operation measured below.
	p.view.Page(70_000, 400)
	p.t.Offset = 100
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 640, Height: 400}, p)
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
		if len(p.visible) == 0 || len(p.t.rows) == 0 {
			return errors.New("filtered viewport did not draw")
		}
		visRows := len(p.t.rows)
		visCols := 0
		for _, c := range p.cols {
			if !c.Hidden {
				visCols++
			}
		}
		m.resetCalls()
		draw()
		if m.cellCalls != visRows*visCols || m.rowCalls > visRows {
			return errors.New("filtered Draw fetched outside viewport")
		}
		// Every visible cell belongs to the filtered result, and CellAt agrees
		// with the cell rectangle after filtering/paging.
		for _, cell := range p.visible {
			srcIdx := p.view.SourceIndex(cell.Index)
			if srcIdx < 0 || srcIdx%8 != 7 || p.view.RowKey(cell.Index) == 0 {
				return errors.New("filtered viewport contains a non-matching row")
			}
			pt := gfx.Point{X: (cell.Rect.Left + cell.Rect.Right) / 2, Y: (cell.Rect.Top + cell.Rect.Bottom) / 2}
			if row, col := p.t.CellAt(pt); row != p.view.RowKey(cell.Index) || col != cell.Column {
				return errors.New("filtered hit mismatch")
			}
		}
		if p.view.CellText(0, 2) != "b" {
			return errors.New("filtered text mismatch")
		}
		if len(p.visible) != visRows*visCols {
			return errors.New("visible cell count mismatch")
		}
		// Empty result: rebuilding the view scans once, but Draw performs zero
		// CellText calls and draws no rows.
		none, err := CompileColumnFilters([]ColumnFilter{{Column: 2, Text: "不存在", Mode: FilterExact}})
		if err != nil {
			return err
		}
		p.view.ResetFiltered(m, p.total, none, nil, nil)
		p.t.Offset = 0
		m.resetCalls()
		draw()
		if p.view.Len() != 0 || m.cellCalls != 0 || len(p.visible) != 0 {
			return errors.New("empty filtered draw fetched cells")
		}
		// Page after rebuilding again: Draw calls CellText only for the
		// viewport cells of the current page, never the whole filtered result.
		p.view.ResetFiltered(m, p.total, filters, nil, nil)
		p.view.Page(12, 3)
		p.t.Offset = 0
		m.resetCalls()
		draw()
		pageRows := min(p.t.Visible, 3)
		if p.view.Len() != 3 || m.cellCalls != pageRows*visCols || m.rowCalls > pageRows+1 {
			return errors.New("paged filtered Draw not viewport bounded")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// p29InputPage exercises a native filter TextField plus a Table with native
// cell editing, so DPI/theme changes cover input geometry and hits end to end.
type p29InputPage struct {
	t             Table
	sel           CellSelection
	editor        CellEditor
	src           *p29Grid
	cols          []Column
	total         int
	filter        host.Edit
	filterRect    gfx.Rect
	tableRect     gfx.Rect
	filterFocused bool
	editFocused   bool
	cellRects     map[CellTarget]gfx.Rect
}

func newP29InputPage() *p29InputPage {
	p := &p29InputPage{
		src: p29BatchGrid(), cols: p29BatchCols(), total: 4,
		cellRects: make(map[CellTarget]gfx.Rect),
	}
	p.filter.Placeholder = "筛选"
	p.t.CellSelection = &p.sel
	p.t.Editor = &p.editor
	p.editor.Editable = func(_, col uint64) bool { return col >= 2 && col <= 4 }
	p.editor.Apply = func(target CellTarget, text string) error {
		p.src.text[target.Row][target.Column] = text
		p.src.version++
		return nil
	}
	return p
}

func (p *p29InputPage) Draw(f *host.Frame) {
	b, px := f.Bounds, f.Px
	p.filterRect = gfx.Rect{Left: b.Left + px(12), Top: b.Top + px(10), Right: b.Right - px(12), Bottom: b.Top + px(42)}
	p.tableRect = gfx.Rect{Left: b.Left + px(12), Top: b.Top + px(52), Right: b.Right - px(12), Bottom: b.Bottom - px(12)}
	_, _ = TextField(f, f.ID(1), &p.filter, p.filterRect)
	p.filterFocused = f.FocusedEditID() == f.ID(1)
	clear(p.cellRects)
	p.t.PaintCell = func(_ *host.Frame, c TableCell) bool {
		p.cellRects[CellTarget{Row: c.Row, Column: c.Column}] = c.Rect
		return false
	}
	p.t.Draw(f, f.ID(2), 80, p.tableRect, p.cols, p.total, p.src)
	p.editFocused = f.FocusedEditID() == host.HashID(f.ID(2), 4)
}

func (p *p29InputPage) Drag(id host.WidgetID, _ host.CommandID, pt gfx.Point, start bool) bool {
	if p.t.Resize(p.cols, id, pt.X, start) {
		return true
	}
	return p.t.DragCells(p.src, p.total, pt, start)
}

func (p *p29InputPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func TestP29ThemesDPIFilterInputHitAndThirtyRoundHandles(t *testing.T) {
	if err := host.Run(func(a *host.App) error {
		p := newP29InputPage()
		p.filter.RequestFocus()
		w, err := a.Open(host.Options{Width: 700, Height: 440, Theme: gfx.DefaultTheme(false)}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() error {
			w.Invalidate()
			win32.Update(h)
			if w.Snapshot() == nil {
				return errors.New("snapshot failed")
			}
			return nil
		}
		if err := draw(); err != nil {
			return err
		}
		if !p.filterFocused {
			return errors.New("filter input did not receive focus")
		}
		// Select and begin editing a stable-key cell; keep the draft across all
		// DPI/theme changes and verify hit/geometry each frame.
		if !p.t.SelectCellAt(p.src, p.total, gfx.Point{
			X: (p.cellRects[CellTarget{102, 2}].Left + p.cellRects[CellTarget{102, 2}].Right) / 2,
			Y: (p.cellRects[CellTarget{102, 2}].Top + p.cellRects[CellTarget{102, 2}].Bottom) / 2,
		}, false) {
			return errors.New("select cell failed")
		}
		if !p.t.BeginEdit(p.src, p.total, p.cols, 102, 2) {
			return errors.New("begin edit failed")
		}
		for _, dpi := range []int32{96, 144, 192, 96} {
			win32.Send(h, 0x2e0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			for _, dark := range []bool{false, true} {
				w.SetTheme(gfx.DefaultTheme(dark))
				if err := draw(); err != nil {
					return err
				}
				if w.DPI() != dpi {
					return errors.New("host DPI not applied")
				}
				px := win32.Client(h)
				if p.filterRect.Left < 0 || p.filterRect.Right > px.Right || p.tableRect.Top <= p.filterRect.Bottom ||
					p.tableRect.Bottom <= p.tableRect.Top || p.filterRect.Right <= p.filterRect.Left {
					return errors.New("filter/table geometry not aligned after DPI/theme")
				}
				if !p.editFocused {
					return errors.New("cell editor lost focus after DPI/theme")
				}
				if !p.t.Editing() {
					return errors.New("draft lost after DPI/theme")
				}
				if r, c := p.t.EditTarget(); r != 102 || c != 2 {
					return errors.New("edit target changed across DPI/theme")
				}
				r, ok := p.t.CellRect(102, 2)
				if !ok || r != p.cellRects[CellTarget{102, 2}] {
					return errors.New("cell rect/hit cache mismatch across DPI/theme")
				}
				pt := gfx.Point{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2}
				if row, col := p.t.CellAt(pt); row != 102 || col != 2 {
					return errors.New("CellAt hit mismatch across DPI/theme")
				}
			}
		}
		// Cancel draft, refocus filter input at 192 DPI and verify the native
		// filter field is still mounted/focusable after DPI changes.
		if !p.t.CancelEdit() {
			return errors.New("cancel edit failed")
		}
		p.filter.RequestFocus()
		if err := draw(); err != nil {
			return err
		}
		if !p.filterFocused {
			return errors.New("filter input lost after DPI changes")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func p29OpenCloseRound(dark bool, dpi int32) error {
	return host.Run(func(a *host.App) error {
		p := newP29InputPage()
		w, err := a.Open(host.Options{Width: 700, Height: 440, Theme: gfx.DefaultTheme(dark)}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		if dpi != 96 {
			win32.Send(h, 0x2e0, uintptr(dpi)|uintptr(dpi)<<16, 0)
		}
		w.Invalidate()
		if w.Snapshot() == nil {
			return errors.New("open snapshot failed")
		}
		p.filter.RequestFocus()
		w.Invalidate()
		if w.Snapshot() == nil {
			return errors.New("filter snapshot failed")
		}
		if !p.t.BeginEdit(p.src, p.total, p.cols, 102, 2) {
			return errors.New("cell edit open failed")
		}
		w.Invalidate()
		if w.Snapshot() == nil {
			return errors.New("editor snapshot failed")
		}
		p.t.CancelEdit()
		return nil
	})
}

func TestP29ThirtyRoundOpenCloseInputAndHandles(t *testing.T) {
	// Warm the window class, child edit pool and font/DIB caches.
	for i := 0; i < 6; i++ {
		if err := p29OpenCloseRound(i%2 == 0, []int32{96, 144, 192}[i%3]); err != nil {
			t.Fatal(err)
		}
	}
	g0, u0, err := uitest.StableHandleBaseline(scrollHandleCounts)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		if err := p29OpenCloseRound(i%2 == 0, []int32{96, 144, 192}[i%3]); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
	}
	g1, u1 := scrollHandleCounts()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	t.Logf("P29 30-round window open/close: GDI %d->%d USER %d->%d delta=%d/%d heap_alloc=%d",
		g0, g1, u0, u1, g1-g0, u1-u0, ms.HeapAlloc)
	if g1 > g0 || u1 > u0 {
		t.Fatalf("P29 handles grew: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
	}
}
