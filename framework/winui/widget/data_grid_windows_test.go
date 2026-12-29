package widget

import (
	"cmp"
	"math"
	"slices"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type gridRows []uint64

func (r gridRows) RowKey(i int) uint64 { return r[i] }
func (r gridRows) CellText(i int, col uint64) string {
	if col == 2 {
		return "第\t\"二\"\n行"
	}
	return string(rune('A' + r[i] - 1))
}

func TestTableSelectionTSV(t *testing.T) {
	r := gridRows{1, 2, 3, 4, 5}
	cols := []Column{{Key: 1, Label: "字母"}, {Key: 3, Hidden: true}, {Key: 2, Label: "备注"}}
	var s RowSelection
	g := Table{Selection: &s, rows: map[host.WidgetID]visibleRow{}}
	selectKey := func(key uint64, ctrl, shift bool) {
		t.Helper()
		id := host.WidgetID(key)
		g.rows[id] = visibleRow{key: key, index: slices.Index(r, key)}
		if !g.SelectRow(id, r, len(r), ctrl, shift) {
			t.Fatal("selection", key)
		}
	}
	selectKey(4, false, false)
	selectKey(1, true, false)
	if !s.Contains(4) || s.Count() != 2 || g.TSV(r, len(r), cols, true) != "字母\t备注\r\nA\t\"第\t\"\"二\"\"\n行\"\r\nD\t\"第\t\"\"二\"\"\n行\"\r\n" {
		t.Fatal("quoted TSV", g.TSV(r, len(r), cols, true))
	}
	selectKey(4, true, false)
	if s.Count() != 1 || s.Contains(4) {
		t.Fatal("toggle")
	}
	selectKey(4, false, false)
	selectKey(2, false, true)
	if s.Count() != 3 || !s.Contains(2) || !s.Contains(3) || !s.Contains(4) {
		t.Fatal("backward range")
	}
	r = gridRows{4, 1, 3, 2}
	if g.TSV(r, len(r), cols[:1], false) != "D\r\nC\r\nB\r\n" {
		t.Fatal("stale source order")
	}
	selectKey(1, false, true)
	if s.Count() != 2 || !s.Contains(4) || !s.Contains(1) {
		t.Fatal("stale range anchor")
	}
	selectKey(2, true, false)
	selectKey(3, true, true)
	if s.Count() != 4 {
		t.Fatal("additive range")
	}
	r = gridRows{1, 3}
	selectKey(3, false, true)
	if s.Count() != 1 || !s.Contains(3) || g.SelectRow(4, r, len(r), false, false) || g.SelectRow(99, r, len(r), false, false) {
		t.Fatal("stale target or filtered anchor")
	}
	s.Clear()
	if g.TSV(r, len(r), cols, true) != "" {
		t.Fatal("header without data")
	}
	g.Selection = nil
	selectKey(3, false, false)
	if g.Selected != 3 || g.TSV(r, len(r), cols[:1], false) != "C\r\n" {
		t.Fatal("single selection")
	}
}

func TestTableColumns(t *testing.T) {
	cols := []Column{{Key: 1, Width: 80}, {Key: 2, Hidden: true}, {Key: 3, Width: 120}, {Key: 4, Width: 120}}
	saved := SaveColumns(cols)
	if !MoveColumn(cols, 4, 0) || !MoveColumn(cols, 4, 2) || cols[2].Key != 4 || MoveColumn(cols, 7, 1) || MoveColumn(cols, 2, 9) {
		t.Fatal("move", cols)
	}
	before := slices.Clone(cols)
	for _, invalid := range [][]ColumnState{{{Key: 1}, {Key: 1}}, {{Key: 0}}, {{Key: 1, Width: -1}}, {{Key: 2, Width: 32768}}} {
		if RestoreColumns(cols, invalid) || !slices.Equal(cols, before) {
			t.Fatal("non-atomic restore")
		}
	}
	cols[0].Label = "改名"
	cols[1].Hidden = false
	cols = append(cols, Column{Key: 5, Hidden: true})
	if !RestoreColumns(cols, append(saved, ColumnState{Key: 9})) || !slices.Equal(SaveColumns(cols[:4]), saved) || cols[4].Key != 5 || cols[0].Label != "改名" {
		t.Fatal("restore", cols)
	}
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		f := &host.Frame{DPI: dpi}
		px := f.Px
		for _, width := range []int32{1, 30, 110, 160, 200, 240, 270, 350} {
			for _, scroll := range []int32{-1, 0, 10, 120, math.MaxInt32} {
				g := Table{Horizontal: true, Frozen: 1, ScrollX: scroll}
				b := rect(10, 10, 10+px(width), 40)
				g.layoutColumns(f, b, cols)
				x := b.Left
				for _, c := range g.columns {
					if c.box.Left != x || c.box.Right <= x || c.box.Right > b.Right || c.key == 2 {
						t.Fatal("clipping", dpi, width, scroll, c)
					}
					x = c.box.Right
				}
				if width >= 112 && (g.columns[0].key != 1 || g.columns[0].box.Right != b.Left+px(80)) {
					t.Fatal("frozen", dpi, width, scroll)
				}
				if scroll == math.MaxInt32 && (g.ScrollX != g.MaxScrollX || g.columns[len(g.columns)-1].key != 4) {
					t.Fatal("tail", dpi, width, scroll)
				}
				if width <= 320 && x != b.Right {
					t.Fatal("gap", dpi, width, scroll)
				}
			}
		}
	}
}

func TestTableView(t *testing.T) {
	r := gridRows{3, 5, 4, 1, 2, 6}
	var v TableView
	visited := 0
	v.Reset(r, len(r), func(i int) bool { visited++; return r[i] != 3 }, func(i, j int) int {
		if d := cmp.Compare(r[i]%2, r[j]%2); d != 0 {
			return d
		}
		return cmp.Compare(r[j], r[i])
	})
	if v.Count() != 5 || v.Len() != 5 || v.RowKey(0) != 6 || v.RowKey(3) != 5 {
		t.Fatal("filter/sort")
	}
	v.Page(1, 2)
	if v.Len() != 2 || v.SourceIndex(0) != 2 || v.CellText(1, 1) != "B" || v.SourceIndex(2) != -1 || visited != len(r) {
		t.Fatal("page")
	}
	v.Page(math.MaxInt, math.MaxInt)
	if v.Len() != 0 || v.RowKey(0) != 0 || v.CellText(-1, 1) != "" {
		t.Fatal("bounds")
	}
	v.Page(0, 0)
	if v.Len() != 5 || visited != len(r) {
		t.Fatal("unexpected rescan")
	}
	v.Reset(r, len(r), nil, func(i, j int) int { return cmp.Compare(r[i]%2, r[j]%2) })
	if v.RowKey(0) != 4 || v.RowKey(3) != 3 {
		t.Fatal("unstable sort")
	}
	v.Reset(r, len(r), nil, nil)
	if v.RowKey(0) != 3 || v.indices != nil {
		t.Fatal("identity")
	}
}

func TestTableSparseSelectionAfterSort(t *testing.T) {
	r := gridRows{1, 2, 3, 4, 5, 6, 7, 8}
	g := Table{Selection: &RowSelection{}, rows: map[host.WidgetID]visibleRow{2: {key: 2, index: 1}, 7: {key: 7, index: 6}}}
	g.SelectRow(7, r, len(r), false, false)
	g.SelectRow(2, r, len(r), true, false)
	cols := []Column{{Key: 1}}
	if got := g.TSV(r, len(r), cols, false); got != "B\r\nG\r\n" {
		t.Fatal("sparse order", got)
	}
	slices.Reverse(r)
	if got := g.TSV(r, len(r), cols, false); got != "G\r\nB\r\n" {
		t.Fatal("stale sparse order", got)
	}
}

type multiPage struct{ dataPage }

func (p *multiPage) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	a := w.Activation()
	p.t.SelectRow(id, p, 1000000, a.Ctrl, a.Shift)
}

func TestTableModifierClicks(t *testing.T) {
	p := &multiPage{}
	p.cols = []Column{{Key: 1, Width: 100}}
	p.t.Selection = &RowSelection{}
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 440, Height: 260}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		click := func(row uint64, flags uintptr) gfx.Color {
			r, ok := p.t.CellRect(row, 1)
			if !ok {
				t.Fatal("missing cell")
			}
			x, y := r.Left+6, r.Top+4
			pt := uintptr(y)<<16 | uintptr(x)
			win32.Send(h, 0x201, flags|1, pt)
			win32.Send(h, 0x202, flags, pt)
			pixel := w.Snapshot().RGBAAt(int(x), int(y))
			return gfx.RGB(pixel.R, pixel.G, pixel.B)
		}
		selected := click(1, 0)
		click(3, 4)
		if p.t.Selection.Count() != 3 {
			t.Fatal("shift range")
		}
		if click(3, 8) == selected || p.t.Selection.Contains(3) || p.t.Selection.Count() != 2 {
			t.Fatal("Ctrl deselection still highlighted")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTableVirtualCells(t *testing.T) {
	p := &dataPage{cols: []Column{{Key: 1, Width: 80}, {Key: 2, Width: 100, Hidden: true}, {Key: 3, Width: 216}, {Key: 4, Width: 216}}}
	p.t.Offset = math.MaxInt
	p.t.Horizontal = true
	p.t.Frozen = 1
	p.t.Selection = &RowSelection{}
	cells := map[[2]uint64]TableCell{}
	p.t.PaintCell = func(f *host.Frame, c TableCell) bool {
		cells[[2]uint64{c.Row, c.Column}] = c
		return c.Column == 1
	}
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 440, Height: 260}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() {
			clear(cells)
			w.Invalidate()
			win32.Update(h)
			if p.count != 5 || p.cells != 5 || len(cells) != 10 {
				t.Fatal("unexpected data fetch", p.count, p.cells, len(cells))
			}
			for _, c := range cells {
				if r, ok := p.t.CellRect(c.Row, c.Column); !ok || r != c.Rect {
					t.Fatal("layout", c)
				}
				row, col := p.t.CellAt(gfx.Point{X: c.Rect.Left, Y: c.Rect.Top})
				if row != c.Row || col != c.Column || c.Index+1 != int(c.Row) {
					t.Fatal("hit", c)
				}
			}
		}
		draw()
		first := uint64(999996)
		pinned, ok := p.t.CellRect(first, 1)
		if !ok {
			t.Fatal("pinned column")
		}
		for id, r := range p.t.rows {
			if r.key == first {
				p.t.SelectRow(id, p, 1000000, false, false)
			}
		}
		before := p.count
		if p.t.TSV(p, 1000000, p.cols, false) != "项目\t项目\t项目\r\n" || p.count-before != 1 {
			t.Fatal("sparse export")
		}
		p.t.ScrollX = math.MaxInt32
		draw()
		if c := cells[[2]uint64{first, 1}]; c.Rect != pinned || !c.Selected {
			t.Fatal("pinned state", c)
		}
		if _, ok := p.t.CellRect(first, 3); ok {
			t.Fatal("invisible column")
		}
		p.t.Offset = 0
		draw()
		if _, ok := p.t.CellRect(first, 1); ok {
			t.Fatal("invisible row")
		}
		c := p.t.columns[0]
		if p.t.Reorder(p.cols, c.grip, 0, true) || !p.t.Reorder(p.cols, c.header, c.box.Left, true) {
			t.Fatal("grip and header conflict")
		}
		for range 2 {
			p.t.Reorder(p.cols, c.header, math.MaxInt32, false)
		}
		if p.cols[3].Key != 1 {
			t.Fatal("move to visible tail", p.cols)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
