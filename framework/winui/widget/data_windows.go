package widget

import (
	"math"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// ListRange returns a half-open window of complete rows. It accepts an
// arbitrary starting offset and never multiplies the total count by height.
func ListRange(total, offset int, height, rowHeight int32) (first, end int) {
	if total <= 0 || height <= 0 || rowHeight <= 0 {
		return 0, 0
	}
	n := min(total, int(height/rowHeight))
	if n == 0 {
		return 0, 0
	}
	first = max(0, min(offset, total-n))
	return first, first + n
}

// TableRows is borrowed during a draw, selection or export. Row keys are stable, unique and
// nonzero even when the source is reordered. CellText sees the column key.
type TableRows interface {
	RowKey(index int) uint64
	CellText(index int, column uint64) string
}

// Column uses logical 96-DPI widths. A zero width fills the remaining
// space on the last column. Sort is -1 descending, 0 unsorted, 1 ascending.
type Column struct {
	Key             uint64
	Label           string
	Width, MinWidth int32
	Align           gfx.Alignment
	Muted           bool
	Sort            int
	Hidden          bool
}

type visibleColumn struct {
	box          gfx.Rect
	index        int
	colPos       int // position among non-hidden columns in cols order
	width        int32
	limit        int32
	key          uint64
	header, grip host.WidgetID
}

type visibleRow struct {
	key   uint64
	index int
	top   int32
}

// TableCell describes a visible data cell. Rect is the clipped client area.
type TableCell struct {
	Row, Column uint64
	Index       int
	Rect        gfx.Rect
	Selected    bool
}

// Table holds only the visible hit targets and column geometry. The caller
// owns the source, selection, sort order, scroll policy and column slice.
type Table struct {
	Offset, Visible     int
	Selected            uint64
	Selection           *RowSelection                     // Optional multi-selection in place of Selected.
	CellSelection       *CellSelection                    // Optional rectangular cell selection over body cells; nil keeps row mode.
	Horizontal          bool                              // Honor widths without shrinking to fit.
	Frozen              int                               // Leading visible columns pinned in horizontal mode, space permitting.
	ScrollX, MaxScrollX int32                             // Logical pixels. Draw clamps ScrollX and updates MaxScrollX.
	PaintCell           func(*host.Frame, TableCell) bool // Return true to skip default text.
	Editor              *CellEditor                       // Optional single native cell editor; nil keeps cell mode read-only.
	rows                map[host.WidgetID]visibleRow
	body                gfx.Rect // drawn data body bounds (rows and visible columns) of the last Draw
	line                int32
	columns             []visibleColumn
	cellDrag            bool
	view                gfx.Rect
	dpi                 int32
	frozenUsed          int
	dragPoint           gfx.Point
	dragWidget          host.WidgetID
	dragCommand         host.CommandID
	auto                bool
	autoAt              time.Time
	autoOffset          int
	autoScrollX         int32
	drag                struct {
		id                   host.WidgetID
		key                  uint64
		x, width, limit, dpi int32
	}
}

// Row returns the last frame's stable row key, or zero for a non-row hit.
func (t *Table) Row(id host.WidgetID) uint64 { return t.rows[id].key }

// CellAt resolves a physical client point against the most recent draw.
func (t *Table) CellAt(pt gfx.Point) (row, column uint64) {
	for _, c := range t.columns {
		if pt.X >= c.box.Left && pt.X < c.box.Right {
			for _, r := range t.rows {
				if pt.Y >= r.top && pt.Y < r.top+t.line {
					return r.key, c.key
				}
			}
			break
		}
	}
	return 0, 0
}

// CellRect locates a visible cell by stable keys, e.g. for Frame.Edit after Draw.
func (t *Table) CellRect(row, column uint64) (gfx.Rect, bool) {
	for _, c := range t.columns {
		if c.key == column {
			for _, r := range t.rows {
				if r.key == row {
					return rect(c.box.Left, r.top, c.box.Right, r.top+t.line), true
				}
			}
			break
		}
	}
	return gfx.Rect{}, false
}

// Header returns the key of an activated column header.
func (t *Table) Header(id host.WidgetID) uint64 {
	for _, c := range t.columns {
		if c.header == id {
			return c.key
		}
	}
	return 0
}

// Resize implements a header separator drag. Forward host.DragView events
// for this table only. The original width is kept in pixels until conversion.
func (t *Table) Resize(cols []Column, id host.WidgetID, x int32, start bool) bool {
	d := &t.drag
	if start {
		d.id = 0
		for _, c := range t.columns {
			if c.grip == id && id != 0 {
				d.limit = c.limit
				d.id, d.key, d.x, d.width = id, c.key, x, c.box.Right-c.box.Left
				if t.Horizontal {
					d.width = c.width
				}
				break
			}
		}
	}
	if id == 0 || d.id != id || d.dpi <= 0 {
		return false
	}
	for i := range cols {
		c := &cols[i]
		if c.Key != d.key {
			continue
		}
		if !start {
			width := math.Round((float64(d.width) + float64(x) - float64(d.x)) * 96 / float64(d.dpi))
			c.Width = min(d.limit, max(32, c.MinWidth, int32(min(32767, max(0, width)))))
		}
		return true
	}
	return false
}

// Draw registers one command for all header, grip and row hits. Dispatch
// via Header, Resize and Row. Reserve a separate track for a ScrollBar.
func (t *Table) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect, cols []Column, total int, src TableRows) {
	clear(t.rows)
	t.columns = t.columns[:0]
	t.view = b
	t.dpi = f.DPI
	t.frozenUsed = 0
	if t.drag.dpi != f.DPI {
		t.drag.id = 0
		t.drag.dpi = f.DPI
	}
	line := f.Px(28)
	t.line = line
	top := b.Top + f.Px(32)
	if line <= 0 || top > b.Bottom || b.Right <= b.Left || len(cols) == 0 {
		t.stopCellDrag()
		t.body = gfx.Rect{}
		t.Visible = 0
		t.MaxScrollX = 0
		return
	}
	f.Fill(b, f.Theme.CardSurface)
	f.Fill(rect(b.Left, b.Top, b.Right, top), f.Theme.Bar)
	autoMoved := t.beforeCellDraw(f, total, top, line)
	t.body = gfx.Rect{}
	t.Visible = 0
	t.MaxScrollX = 0
	t.layoutColumns(f, rect(b.Left, b.Top, b.Right, top), cols)
	if len(t.columns) == 0 {
		t.stopCellDrag()
		return
	}
	for i := range t.columns {
		c := &t.columns[i]
		col := cols[c.index]
		r := c.box
		key := host.HashID(host.HashID(id, 1), col.Key)
		c.header = host.HashID(key, 1)
		hit := r
		if r.Right < b.Right && r.Right-r.Left >= f.Px(7) && (i < len(t.columns)-1 || t.Horizontal) {
			hit.Right = r.Right - f.Px(7)
			c.grip = host.HashID(key, 2)
			st := f.Hit(c.grip, cmd, rect(hit.Right, b.Top, r.Right, top))
			f.Cursor(rect(hit.Right, b.Top, r.Right, top), host.CursorSizeWE)
			ink := f.Theme.BorderStrong
			if st.Hovered || st.Focused || st.Pressed {
				ink = f.Theme.Accent
			}
			f.Fill(rect(r.Right-f.Px(4), b.Top+f.Px(6), r.Right-f.Px(3), top-f.Px(6)), ink)
		}
		paintDataHeader(f, hit, col.Label, col.Align, f.Hit(c.header, cmd, hit), col.Sort)
	}
	t.Visible = int((b.Bottom - top) / line)
	if t.Visible == 0 {
		t.stopCellDrag()
		return
	}
	first, end := ListRange(total, t.Offset, b.Bottom-top, line)
	t.Offset = first
	if first == end || src == nil {
		t.stopCellAuto()
		return
	}
	if t.rows == nil {
		t.rows = make(map[host.WidgetID]visibleRow, end-first)
	}
	scope := host.HashID(id, 2)
	clip := f.ClipBounds()
	rowTop := top
	t.body = rect(max(clip.Left, t.columns[0].box.Left), max(clip.Top, top),
		min(clip.Right, t.columns[len(t.columns)-1].box.Right), min(clip.Bottom, top+int32(end-first)*line))
	if autoMoved {
		t.extendAutoCell(src, total, t.dragPoint, rowTop)
	}
	t.validateCellEdit(src, total, cols)
	loR, loC, hiR, hiC, hasRange := t.CellSelection.highlightBounds(src, total, cols)
	selRow := func(i int) bool { return hasRange && i >= loR && i <= hiR }
	selCol := func(p int) bool { return p >= loC && p <= hiC }
	var selBox gfx.Rect
	hasSelBox := false
	for i := first; i < end; i++ {
		k := src.RowKey(i)
		rid := host.HashID(scope, k)
		t.rows[rid] = visibleRow{k, i, top}
		r := rect(b.Left, top, b.Right, top+line)
		selected := t.CellSelection == nil && t.selected(k)
		state := f.Hit(rid, cmd, r)
		if t.CellSelection != nil {
			state.Focused = false
		}
		// Ctrl-click may leave keyboard focus on a deselected row.
		markFocus := t.CellSelection == nil && t.Selection != nil && !selected && state.Focused
		if markFocus {
			state.Focused = false
		}
		paintDataRow(f, r, i%2 != 0, selected, state)
		if markFocus {
			f.Fill(rect(r.Left, r.Top, min(r.Right, r.Left+f.Px(2)), r.Bottom), f.Theme.Accent)
		}
		for ci := range t.columns {
			c := &t.columns[ci]
			cell := rect(c.box.Left, top, c.box.Right, top+line)
			editingCell := t.Editor != nil && t.Editor.editing && t.Editor.target.Row == k && t.Editor.target.Column == c.key
			cellSelected := selected
			if t.CellSelection != nil {
				cellSelected = selRow(i) && selCol(c.colPos)
				if cellSelected {
					f.Fill(cell, f.Theme.AccentSoft)
					if !hasSelBox {
						selBox, hasSelBox = cell, true
					} else {
						selBox.Left = min(selBox.Left, cell.Left)
						selBox.Top = min(selBox.Top, cell.Top)
						selBox.Right = max(selBox.Right, cell.Right)
						selBox.Bottom = max(selBox.Bottom, cell.Bottom)
					}
				}
			}
			if editingCell {
				f.Fill(cell, f.Theme.Search)
			}
			if t.PaintCell != nil && t.PaintCell(f, TableCell{Row: k, Column: c.key, Index: i, Rect: cell, Selected: cellSelected}) {
				continue
			}
			if editingCell {
				continue
			}
			col := cols[c.index]
			paintDataCell(f, cell, src.CellText(i, c.key), col.Align, col.Muted)
		}
		top += line
	}
	if t.CellSelection != nil && hasSelBox {
		// One-pixel accent outline of the visible portion of the selected range.
		edge := f.Theme.Accent
		f.Fill(rect(selBox.Left, selBox.Top, selBox.Right, selBox.Top+1), edge)
		f.Fill(rect(selBox.Left, selBox.Bottom-1, selBox.Right, selBox.Bottom), edge)
		f.Fill(rect(selBox.Left, selBox.Top, selBox.Left+1, selBox.Bottom), edge)
		f.Fill(rect(selBox.Right-1, selBox.Top, selBox.Right, selBox.Bottom), edge)
	}
	t.drawCellEditor(f, id, cols, src, total, rowTop)
	if t.cellDrag {
		t.autoOffset = t.Offset
		t.autoScrollX = t.ScrollX
	}
}
