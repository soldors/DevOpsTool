package widget

import (
	"errors"
	"fmt"
	"math"
)

// TableLayoutVersion is the schema version written by SaveTableLayout and
// accepted by RestoreTableLayout. Unknown versions are rejected atomically.
const TableLayoutVersion = 1

var (
	// ErrTableLayoutVersion reports an unsupported layout schema version.
	ErrTableLayoutVersion = errors.New("winui: unsupported table layout version")
	// ErrTableLayoutInvalid reports malformed layout contents.
	ErrTableLayoutInvalid = errors.New("winui: invalid table layout")
)

// TableLayout is a versioned, caller-owned column layout snapshot. It stores
// display order, widths, hidden flags, frozen visible-column count and one
// sort indicator; it never stores filter text or data values. Callers own
// serialization and storage.
type TableLayout struct {
	Version int
	Columns []ColumnState
	Frozen  int
	SortKey uint64
	SortDir int // -1 descending, 0 unsorted, 1 ascending
}

// SaveTableLayout returns an independent versioned snapshot using
// SaveColumns. An invalid sort direction or zero SortKey is stored as
// unsorted; negative Frozen is clamped to zero.
func SaveTableLayout(cols []Column, frozen int, sortKey uint64, sortDir int) TableLayout {
	if frozen < 0 {
		frozen = 0
	}
	if sortKey == 0 || (sortDir != -1 && sortDir != 1) {
		sortKey, sortDir = 0, 0
	}
	return TableLayout{
		Version: TableLayoutVersion,
		Columns: SaveColumns(cols),
		Frozen:  frozen,
		SortKey: sortKey,
		SortDir: sortDir,
	}
}

// RestoreTableLayout validates the complete layout first and applies it
// atomically. It reuses RestoreColumns: columns absent from the current slice
// are ignored, new columns keep defaults and are appended, and the slice only
// changes after every validation succeeds. Duplicate/zero keys, widths outside
// [0,32767], an unknown version, an invalid sort direction, a mismatched
// SortKey/SortDir pair, a negative Frozen, or Frozen beyond the resulting
// visible columns fail without changing cols. A saved SortKey whose column has
// since disappeared is ignored (all Sort fields become 0).
func RestoreTableLayout(cols []Column, layout TableLayout) error {
	if layout.Version != TableLayoutVersion {
		return fmt.Errorf("%w: got %d want %d", ErrTableLayoutVersion, layout.Version, TableLayoutVersion)
	}
	if layout.Frozen < 0 {
		return fmt.Errorf("%w: frozen=%d", ErrTableLayoutInvalid, layout.Frozen)
	}
	if layout.SortDir != -1 && layout.SortDir != 0 && layout.SortDir != 1 {
		return fmt.Errorf("%w: sort direction %d", ErrTableLayoutInvalid, layout.SortDir)
	}
	if layout.SortKey == 0 && layout.SortDir != 0 {
		return fmt.Errorf("%w: sort direction without key", ErrTableLayoutInvalid)
	}
	if layout.SortKey != 0 && layout.SortDir == 0 {
		return fmt.Errorf("%w: sort key without direction", ErrTableLayoutInvalid)
	}
	next := append([]Column(nil), cols...)
	if !RestoreColumns(next, layout.Columns) {
		return fmt.Errorf("%w: duplicate/zero column key or width out of range", ErrTableLayoutInvalid)
	}
	visible := 0
	for _, c := range next {
		if !c.Hidden {
			visible++
		}
	}
	if layout.Frozen > visible {
		return fmt.Errorf("%w: frozen=%d exceeds %d visible columns", ErrTableLayoutInvalid, layout.Frozen, visible)
	}
	for i := range next {
		next[i].Sort = 0
	}
	if layout.SortKey != 0 {
		for i := range next {
			if next[i].Key == layout.SortKey {
				next[i].Sort = layout.SortDir
				break
			}
		}
	}
	copy(cols, next)
	return nil
}

// SaveLayout snapshots the table's frozen count and the first nonzero column
// Sort direction alongside SaveColumns. The caller chooses serialization and
// where to store the result; the framework never reads or writes user config.
func (t *Table) SaveLayout(cols []Column) TableLayout {
	frozen, sortKey, sortDir := 0, uint64(0), 0
	if t != nil {
		frozen = t.Frozen
	}
	for _, c := range cols {
		if c.Sort == -1 || c.Sort == 1 {
			sortKey, sortDir = c.Key, c.Sort
			break
		}
	}
	return SaveTableLayout(cols, frozen, sortKey, sortDir)
}

// RestoreLayout validates and applies a versioned layout, then revalidates
// the table's frozen count, horizontal/vertical scroll position and stable-key
// cell selection/editor state. Column layout errors leave the table unchanged.
// Row selection keys are inherently stable and are left intact; cell selection
// and an active editor are cleared when their endpoint column is hidden/removed
// or their row disappeared. Draw remains O(viewport).
func (t *Table) RestoreLayout(src TableRows, total int, cols []Column, layout TableLayout) error {
	if err := RestoreTableLayout(cols, layout); err != nil {
		return err
	}
	if t == nil {
		return fmt.Errorf("%w: nil table", ErrTableLayoutInvalid)
	}
	t.Frozen = layout.Frozen
	t.clampScrollForColumns(cols)
	if total < 0 {
		total = 0
	}
	if total == 0 {
		t.Offset = 0
	} else {
		maxOffset := max(0, total-max(0, t.Visible))
		if t.Offset < 0 {
			t.Offset = 0
		}
		if t.Offset > maxOffset {
			t.Offset = maxOffset
		}
	}
	t.RevalidateCells(src, total, cols)
	return nil
}

// clampScrollForColumns mirrors layoutColumns' horizontal overflow formula so
// RestoreLayout can clamp ScrollX immediately without waiting for the next Draw.
func (t *Table) clampScrollForColumns(cols []Column) {
	if !t.Horizontal || t.dpi <= 0 || t.view.Right <= t.view.Left {
		t.ScrollX, t.MaxScrollX = 0, 0
		return
	}
	var content int64
	for _, c := range cols {
		if c.Hidden {
			continue
		}
		content += int64(p18Scale(min(32767, max(32, c.MinWidth, c.Width)), t.dpi))
	}
	view := int64(t.view.Right - t.view.Left)
	if content <= view {
		t.ScrollX, t.MaxScrollX = 0, 0
		return
	}
	overflow := content - view
	maxScroll := (overflow*96 + int64(t.dpi) - 1) / int64(t.dpi)
	if maxScroll > math.MaxInt32 {
		maxScroll = math.MaxInt32
	}
	t.MaxScrollX = int32(maxScroll)
	if t.ScrollX < 0 {
		t.ScrollX = 0
	}
	if t.ScrollX > t.MaxScrollX {
		t.ScrollX = t.MaxScrollX
	}
}
