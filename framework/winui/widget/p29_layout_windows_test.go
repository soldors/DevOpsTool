package widget

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/soldors/winui/host"
)

func p29LayoutCols() []Column {
	return []Column{
		{Key: 1, Label: "编号", Width: 90, MinWidth: 40},
		{Key: 2, Label: "名称", Width: 120, MinWidth: 60, Sort: -1},
		{Key: 3, Label: "状态", Width: 80, MinWidth: 40},
		{Key: 4, Label: "隐藏", Width: 70, MinWidth: 30, Hidden: true},
		{Key: 5, Label: "数量", Width: 110, MinWidth: 50},
	}
}

func TestP29VersionedLayoutRoundTripAndSerialization(t *testing.T) {
	cols := p29LayoutCols()
	tab := &Table{Frozen: 2, Horizontal: true}
	layout := tab.SaveLayout(cols)
	if layout.Version != TableLayoutVersion || layout.Frozen != 2 || layout.SortKey != 2 || layout.SortDir != -1 {
		t.Fatalf("saved layout=%+v", layout)
	}
	if len(layout.Columns) != len(cols) || layout.Columns[1].Key != 2 || layout.Columns[1].Width != 120 || !layout.Columns[3].Hidden {
		t.Fatalf("saved columns=%+v", layout.Columns)
	}
	// Snapshot is independent from later mutation of the source columns.
	cols[0].Width = 999
	cols[3].Hidden = false
	if layout.Columns[0].Width != 90 || !layout.Columns[3].Hidden {
		t.Fatal("SaveLayout aliased live columns")
	}
	// JSON serialization is caller-owned and must round-trip without filters.
	raw, err := json.Marshal(layout)
	if err != nil {
		t.Fatal(err)
	}
	var decoded TableLayout
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := RestoreTableLayout(cols, decoded); err != nil {
		t.Fatalf("restore decoded layout: %v", err)
	}
	if cols[0].Width != 90 || cols[1].Width != 120 || cols[1].Sort != -1 || !cols[3].Hidden || cols[4].Width != 110 {
		t.Fatalf("restored columns=%+v", cols)
	}
	for i, c := range cols {
		if c.Key != uint64(i+1) {
			t.Fatalf("restored order changed at %d: %+v", i, cols)
		}
	}

	// Restore preserves current labels/defaults for columns introduced after
	// the snapshot, ignores removed columns, and restores order/width/hidden.
	current := []Column{
		{Key: 1, Label: "编号+", Width: 11, MinWidth: 40, Sort: 1},
		{Key: 3, Label: "状态+", Width: 22, MinWidth: 40, Hidden: false, Sort: 1},
		{Key: 6, Label: "新增列", Width: 77, MinWidth: 44},
		{Key: 2, Label: "名称+", Width: 33, MinWidth: 60},
	}
	layout2 := TableLayout{
		Version: TableLayoutVersion,
		Columns: []ColumnState{
			{Key: 4, Width: 70, Hidden: true}, // removed -> ignored
			{Key: 3, Width: 150, Hidden: false},
			{Key: 2, Width: 130, Hidden: false},
			{Key: 1, Width: 100, Hidden: true},
		},
		Frozen:  1,
		SortKey: 3, SortDir: 1,
	}
	tab = &Table{Frozen: 0}
	if err := tab.RestoreLayout(nil, 0, current, layout2); err != nil {
		t.Fatal(err)
	}
	if tab.Frozen != 1 || len(current) != 4 || current[0].Key != 3 || current[1].Key != 2 ||
		current[2].Key != 1 || current[3].Key != 6 {
		t.Fatalf("restore order/frozen wrong: frozen=%d cols=%+v", tab.Frozen, current)
	}
	if current[0].Width != 150 || current[1].Width != 130 || current[2].Width != 100 || !current[2].Hidden ||
		current[3].Label != "新增列" || current[3].Width != 77 || current[3].Hidden || current[3].Sort != 0 {
		t.Fatalf("restore values/defaults wrong: %+v", current)
	}
	if current[0].Sort != 1 || current[0].Label != "状态+" || current[1].Sort != 0 || current[2].Sort != 0 {
		t.Fatalf("restore sort/labels wrong: %+v", current)
	}
	// SaveColumns remains reusable and sees the restored order.
	saved := SaveColumns(current)
	if saved[0].Key != 3 || saved[0].Width != 150 || saved[3].Key != 6 || saved[3].Width != 77 {
		t.Fatalf("SaveColumns after layout=%+v", saved)
	}
	// Frozen counts only visible columns after restore.
	layout2.Frozen = 4 // only 3 visible (key1 hidden)
	current = append([]Column(nil), current...)
	if err := RestoreTableLayout(current, layout2); err == nil || !errors.Is(err, ErrTableLayoutInvalid) {
		t.Fatalf("frozen beyond visible columns accepted: %v", err)
	}
	// Exactly visible count is valid.
	layout2.Frozen = 3
	if err := RestoreTableLayout(current, layout2); err != nil {
		t.Fatalf("frozen=visible count rejected: %v", err)
	}
}

func TestP29LayoutRestoreAtomicRejectsAndRevalidates(t *testing.T) {
	g := p29NewBasicGrid([]uint64{1, 2, 3, 4, 5}, map[uint64]map[uint64]string{
		1: {1: "a", 2: "b", 3: "c", 4: "d"},
		2: {1: "e", 2: "f", 3: "g", 4: "h"},
		3: {1: "i", 2: "j", 3: "k", 4: "l"},
		4: {1: "m", 2: "n", 3: "o", 4: "p"},
		5: {1: "q", 2: "r", 3: "s", 4: "t"},
	})
	cols := []Column{
		{Key: 1, Label: "一", Width: 100, MinWidth: 40},
		{Key: 2, Label: "二", Width: 100, MinWidth: 40},
		{Key: 3, Label: "三", Width: 100, MinWidth: 40},
		{Key: 4, Label: "四", Width: 100, MinWidth: 40},
	}
	base := SaveTableLayout(cols, 2, 2, 1)
	var sel CellSelection
	sel.setCell(2, 2, 1)
	sel.extendCell(4, 4, 3)
	editor := &CellEditor{Editable: func(_, _ uint64) bool { return true }}
	tab := &Table{
		Horizontal: true, Frozen: 2, Offset: 2, Visible: 3,
		ScrollX:       500,
		CellSelection: &sel, Editor: editor,
	}
	// Establish real geometry without a window: layoutColumns computes
	// MaxScrollX from view/dpi, then BeginEdit sets a stable editor target.
	tab.dpi, tab.view = 96, rect(0, 0, 260, 400)
	tab.layoutColumns(&host.Frame{DPI: 96}, rect(0, 0, 260, 32), cols)
	beforeScroll := tab.ScrollX
	tab.Offset = 2
	if !tab.BeginEdit(g, len(g.keys), cols, 4, 4) {
		t.Fatal("begin edit fixture failed")
	}
	beforeCols := slices.Clone(cols)
	beforeSel := sel
	beforeToken := tab.EditToken()
	editRow, editCol := tab.EditTarget()
	if editRow != 4 || editCol != 4 {
		t.Fatalf("edit fixture target=%d/%d", editRow, editCol)
	}
	invalid := []struct {
		name   string
		layout TableLayout
		target error
	}{
		{"unknown version", func() TableLayout { l := base; l.Version = 99; return l }(), ErrTableLayoutVersion},
		{"zero version", func() TableLayout { l := base; l.Version = 0; return l }(), ErrTableLayoutVersion},
		{"duplicate key", func() TableLayout {
			l := base
			l.Columns = []ColumnState{{Key: 1, Width: 100}, {Key: 1, Width: 80}}
			return l
		}(), ErrTableLayoutInvalid},
		{"zero key", func() TableLayout {
			l := base
			l.Columns = []ColumnState{{Key: 0, Width: 100}}
			return l
		}(), ErrTableLayoutInvalid},
		{"negative width", func() TableLayout {
			l := base
			l.Columns = []ColumnState{{Key: 1, Width: -1}}
			return l
		}(), ErrTableLayoutInvalid},
		{"too wide", func() TableLayout {
			l := base
			l.Columns = []ColumnState{{Key: 1, Width: 32768}}
			return l
		}(), ErrTableLayoutInvalid},
		{"negative frozen", func() TableLayout { l := base; l.Frozen = -1; return l }(), ErrTableLayoutInvalid},
		{"frozen too high", func() TableLayout { l := base; l.Frozen = 5; return l }(), ErrTableLayoutInvalid},
		{"bad sort", func() TableLayout { l := base; l.SortDir = 2; return l }(), ErrTableLayoutInvalid},
		{"sort key without dir", func() TableLayout { l := base; l.SortDir = 0; return l }(), ErrTableLayoutInvalid},
		{"sort dir without key", func() TableLayout { l := base; l.SortKey = 0; l.SortDir = 1; return l }(), ErrTableLayoutInvalid},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			err := tab.RestoreLayout(g, len(g.keys), cols, tc.layout)
			if !errors.Is(err, tc.target) {
				t.Fatalf("err=%v want %v", err, tc.target)
			}
			if !slices.Equal(cols, beforeCols) || !slices.Equal(selKeys(sel), selKeys(beforeSel)) ||
				tab.Frozen != 2 || tab.Offset != 2 || tab.ScrollX != beforeScroll ||
				!tab.Editing() || editRow != 4 || editCol != 4 || tab.EditToken() != beforeToken {
				t.Fatalf("failed restore mutated state: cols=%+v frozen=%d off=%d scroll=%d editing=%v sel=%v",
					cols, tab.Frozen, tab.Offset, tab.ScrollX, tab.Editing(), selKeys(sel))
			}
		})
	}
	// Valid restore that hides the selection/editor endpoint column and shrinks
	// widths must revalidate selection, editor, frozen and scroll/offset.
	layout := SaveTableLayout(cols, 1, 2, -1)
	layout.Columns = []ColumnState{
		{Key: 3, Width: 90}, {Key: 2, Width: 90}, {Key: 1, Width: 90}, {Key: 4, Width: 90, Hidden: true},
	}
	if err := tab.RestoreLayout(g, 3, cols, layout); err != nil {
		t.Fatal(err)
	}
	if tab.Frozen != 1 || cols[0].Key != 3 || cols[0].Sort != 0 || cols[1].Sort != -1 || !cols[3].Hidden {
		t.Fatalf("valid restore layout wrong: frozen=%d cols=%+v", tab.Frozen, cols)
	}
	if sel.Active() || tab.Editing() || !errors.Is(tab.EditError(), ErrCellEditTarget) {
		t.Fatalf("hidden endpoint not revalidated: selActive=%v editing=%v editErr=%v", sel.Active(), tab.Editing(), tab.EditError())
	}
	if tab.Offset > 0 { // total 3, Visible 3 -> max offset 0
		t.Fatalf("offset not clamped after restore: %d", tab.Offset)
	}
	// 3 visible columns x 90 = 270 > view 260 => max scroll ceil(10*96/96)=10.
	if tab.MaxScrollX != 10 || tab.ScrollX != 10 {
		t.Fatalf("scroll not clamped after restore: scroll=%d max=%d", tab.ScrollX, tab.MaxScrollX)
	}

	// Hidden/frozen restored layout still lays out only visible columns and
	// honors the frozen count in horizontal mode.
	tab.ScrollX = 5
	tab.columns = tab.columns[:0]
	tab.layoutColumns(&host.Frame{DPI: 96}, rect(0, 0, 260, 32), cols)
	if tab.frozenUsed != 1 || tab.columns[0].key != 3 {
		t.Fatalf("restored frozen/hidden layout: used=%d first=%+v", tab.frozenUsed, tab.columns)
	}
}

func selKeys(s CellSelection) []uint64 {
	if !s.Active() {
		return nil
	}
	return []uint64{s.anchorRow, s.anchorCol, s.activeRow, s.activeCol}
}
