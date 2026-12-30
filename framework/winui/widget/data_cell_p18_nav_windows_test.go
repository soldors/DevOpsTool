package widget

import (
	"testing"

	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

func TestP18KeyboardNavigationAndSelectAll(t *testing.T) {
	m := &millionRows{vals: []string{"甲", "乙", "丙"}}
	cols := []Column{
		{Key: 1, Label: "一", Width: 90},
		{Key: 2, Label: "二", Width: 90},
		{Key: 3, Label: "隐", Width: 90, Hidden: true},
		{Key: 4, Label: "四", Width: 90},
		{Key: 5, Label: "五", Width: 90},
	}
	p := &cellPage{src: m, cols: cols, cmd: 81, total: 1_000_000}
	p.t.Offset = 700_000
	var s CellSelection
	p.t.CellSelection = &s
	key := func(ev host.KeyEvent) bool { return p.t.Key(m, p.total, cols, ev) }
	rowKey := func(i int) uint64 { return uint64(i+1)*3 + 1 }

	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 640, Height: 400}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() { w.Invalidate(); win32.Update(h) }
		draw()

		// Ctrl+Home from an inactive selection at mid-table: only endpoint keys.
		m.resetCalls()
		if !key(host.KeyEvent{Key: 36, Ctrl: true}) {
			t.Fatal("Ctrl+Home not handled")
		}
		rc, cc := m.rowCalls, m.cellCalls
		if ar, ac := s.Anchor(); ar != rowKey(0) || ac != 1 {
			t.Fatalf("Ctrl+Home anchor %d/%d want %d/1", ar, ac, rowKey(0))
		}
		if er, ec := s.Endpoint(); er != rowKey(0) || ec != 1 {
			t.Fatalf("Ctrl+Home endpoint %d/%d", er, ec)
		}
		if p.t.Offset != 0 || p.t.Visible <= 0 || rc > 2 || cc != 0 {
			t.Fatalf("Ctrl+Home offset=%d visible=%d rowCalls=%d cellCalls=%d", p.t.Offset, p.t.Visible, rc, cc)
		}

		// Arrow navigation skips hidden columns and never reads CellText.
		m.resetCalls()
		if !key(host.KeyEvent{Key: 40}) { // Down row 1
			t.Fatal("Down not handled")
		}
		if ar, _ := s.Anchor(); ar != rowKey(1) {
			t.Fatalf("Down anchor %d want %d", ar, rowKey(1))
		}
		m.resetCalls()
		if !key(host.KeyEvent{Key: 39}) || !key(host.KeyEvent{Key: 39}) { // Right twice -> key 4
			t.Fatal("Right not handled")
		}
		if _, ec := s.Endpoint(); ec != 4 {
			t.Fatalf("Right endpoint col %d want 4", ec)
		}
		if m.cellCalls != 0 || m.rowCalls > 10 {
			t.Fatalf("navigation scanned source: row=%d cell=%d", m.rowCalls, m.cellCalls)
		}
		if !key(host.KeyEvent{Key: 37}) { // Left skips hidden to key 2
			t.Fatal("Left not handled")
		}
		if _, ec := s.Endpoint(); ec != 2 {
			t.Fatalf("Left endpoint col %d want 2", ec)
		}
		if !key(host.KeyEvent{Key: 36}) { // Home first visible col
			t.Fatal("Home not handled")
		}
		if _, ec := s.Endpoint(); ec != 1 {
			t.Fatalf("Home col %d", ec)
		}
		if !key(host.KeyEvent{Key: 35}) { // End last visible col
			t.Fatal("End not handled")
		}
		if _, ec := s.Endpoint(); ec != 5 {
			t.Fatalf("End col %d want 5", ec)
		}

		// Shift extends from the anchor; plain movement replaces anchor.
		s.setCell(rowKey(10), 2, 10)
		if !key(host.KeyEvent{Key: 40, Shift: true}) {
			t.Fatal("Shift+Down not handled")
		}
		if ar, ac := s.Anchor(); ar != rowKey(10) || ac != 2 {
			t.Fatalf("Shift changed anchor %d/%d", ar, ac)
		}
		if er, ec := s.Endpoint(); er != rowKey(11) || ec != 2 {
			t.Fatalf("Shift endpoint %d/%d", er, ec)
		}

		// PageUp/PageDown move by one viewport, clipped at row bounds.
		page := max(1, p.t.Visible)
		s.setCell(rowKey(100), 1, 100)
		if !key(host.KeyEvent{Key: 34}) {
			t.Fatal("PageDown not handled")
		}
		if er, _ := s.Endpoint(); er != rowKey(100+page) {
			t.Fatalf("PageDown row %d want %d", er, rowKey(100+page))
		}
		if !key(host.KeyEvent{Key: 33}) {
			t.Fatal("PageUp not handled")
		}
		if er, _ := s.Endpoint(); er != rowKey(100) {
			t.Fatalf("PageUp row %d want %d", er, rowKey(100))
		}

		// Ctrl+End reaches last row & last non-hidden col; Ctrl+Home returns.
		m.resetCalls()
		if !key(host.KeyEvent{Key: 35, Ctrl: true}) {
			t.Fatal("Ctrl+End not handled")
		}
		rc, cc = m.rowCalls, m.cellCalls
		if ar, ac := s.Anchor(); ar != rowKey(999_999) || ac != 5 {
			t.Fatalf("Ctrl+End anchor %d/%d", ar, ac)
		}
		if p.t.Offset != p.total-p.t.Visible || rc > 4 || cc != 0 {
			t.Fatalf("Ctrl+End offset=%d want=%d rowCalls=%d cellCalls=%d", p.t.Offset, p.total-p.t.Visible, rc, cc)
		}

		// Ctrl+A stores only two endpoint row keys and never calls CellText.
		m.resetCalls()
		if !key(host.KeyEvent{Key: 'A', Ctrl: true}) {
			t.Fatal("Ctrl+A not handled")
		}
		rc, cc = m.rowCalls, m.cellCalls
		if ar, ac := s.Anchor(); ar != rowKey(0) || ac != 1 {
			t.Fatalf("Ctrl+A anchor %d/%d", ar, ac)
		}
		if er, ec := s.Endpoint(); er != rowKey(999_999) || ec != 5 {
			t.Fatalf("Ctrl+A endpoint %d/%d", er, ec)
		}
		if rows, ncols := s.Size(cols); rows != 1_000_000 || ncols != 4 {
			t.Fatalf("Ctrl+A size %d×%d", rows, ncols)
		}
		if rc != 2 || cc != 0 {
			t.Fatalf("Ctrl+A scanned rows=%d cells=%d", rc, cc)
		}
		// Empty table clears; all-hidden columns clear; row mode untouched.
		if !key(host.KeyEvent{Key: 'A', Ctrl: true}) {
			t.Fatal("Ctrl+A second call")
		}
		if !p.t.Key(m, 0, cols, host.KeyEvent{Key: 'A', Ctrl: true}) || s.Active() {
			t.Fatal("empty Ctrl+A did not clear")
		}
		hidden := append([]Column(nil), cols...)
		for i := range hidden {
			hidden[i].Hidden = true
		}
		s.setCell(rowKey(1), 1, 1)
		if !p.t.Key(m, p.total, hidden, host.KeyEvent{Key: 'A', Ctrl: true}) || s.Active() {
			t.Fatal("all-hidden Ctrl+A did not clear")
		}
		p.t.CellSelection = nil
		if p.t.Key(m, p.total, cols, host.KeyEvent{Key: 40}) {
			t.Fatal("row mode intercepted key")
		}
		p.t.CellSelection = &s
		draw()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestP18HorizontalNavigationRevealAndFrozen(t *testing.T) {
	g := &selGrid{keys: make([]uint64, 30), text: map[uint64]map[uint64]string{}}
	for i := range g.keys {
		k := uint64(500 + i)
		g.keys[i] = k
		g.text[k] = map[uint64]string{1: "a", 2: "b", 4: "d", 5: "e", 6: "f", 7: "g", 8: "h"}
	}
	cols := []Column{
		{Key: 1, Label: "C1", Width: 110}, {Key: 2, Label: "C2", Width: 110},
		{Key: 3, Label: "H", Width: 90, Hidden: true},
		{Key: 4, Label: "C4", Width: 110}, {Key: 5, Label: "C5", Width: 110},
		{Key: 6, Label: "C6", Width: 110}, {Key: 7, Label: "C7", Width: 110},
		{Key: 8, Label: "C8", Width: 110},
	}
	p := &cellPage{src: g, cols: cols, cmd: 82, total: len(g.keys)}
	p.t.Horizontal = true
	p.t.Frozen = 1
	var s CellSelection
	p.t.CellSelection = &s
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 460, Height: 300}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() { w.Invalidate(); win32.Update(h) }
		draw()
		if p.t.MaxScrollX <= 0 || len(p.t.columns) < 2 || p.t.columns[0].key != 1 {
			t.Fatalf("horizontal fixture not ready: max=%d cols=%+v", p.t.MaxScrollX, p.t.columns)
		}
		frozenLeft := p.t.columns[0].box.Left
		if !p.t.Key(g, p.total, cols, host.KeyEvent{Key: 36, Ctrl: true}) {
			t.Fatal("Ctrl+Home")
		}
		// Move right across hidden column 3 to key 8 (offscreen); ScrollX must reveal it.
		for i := 0; i < 6; i++ {
			if !p.t.Key(g, p.total, cols, host.KeyEvent{Key: 39}) {
				t.Fatal("Right", i)
			}
		}
		if _, ec := s.Endpoint(); ec != 8 {
			t.Fatalf("rightmost endpoint %d want 8", ec)
		}
		if p.t.ScrollX <= 0 {
			t.Fatal("horizontal navigation did not scroll")
		}
		draw()
		if p.t.columns[0].key != 1 || p.t.columns[0].box.Left != frozenLeft {
			t.Fatalf("frozen column moved: %+v want left=%d", p.t.columns[0], frozenLeft)
		}
		found8 := false
		for _, c := range p.t.columns {
			if c.key == 8 {
				found8 = true
				if c.box.Right > p.t.view.Right {
					t.Fatalf("revealed col box outside view: %+v", c.box)
				}
			}
		}
		if !found8 {
			t.Fatalf("key 8 not visible after reveal: %+v", p.t.columns)
		}
		// End/Home use currently visible columns; Ctrl+End/.Home use full table edges.
		if !p.t.Key(g, p.total, cols, host.KeyEvent{Key: 36, Ctrl: true}) {
			t.Fatal("Ctrl+Home 2")
		}
		draw()
		if _, ec := s.Endpoint(); ec != 1 || p.t.ScrollX != 0 {
			t.Fatalf("Ctrl+Home col=%d scroll=%d", ec, p.t.ScrollX)
		}
		if !p.t.Key(g, p.total, cols, host.KeyEvent{Key: 35, Ctrl: true}) {
			t.Fatal("Ctrl+End")
		}
		if er, ec := s.Endpoint(); er != g.keys[len(g.keys)-1] || ec != 8 {
			t.Fatalf("Ctrl+End endpoint %d/%d", er, ec)
		}
		if p.t.ScrollX <= 0 || p.t.Offset != p.total-p.t.Visible {
			t.Fatalf("Ctrl+End scroll=%d offset=%d", p.t.ScrollX, p.t.Offset)
		}
		draw()
		for _, c := range p.t.columns {
			if c.key == 1 && c.box.Left != frozenLeft {
				t.Fatalf("frozen column moved at Ctrl+End: %+v", c)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
