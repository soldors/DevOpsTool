package widget

import (
	"math"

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

// TableRows is read only during Draw. Row keys are stable, unique and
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
}

type visibleColumn struct {
	box          gfx.Rect
	limit        int32
	key          uint64
	header, grip host.WidgetID
}

// Table holds only the visible hit targets and column geometry. The caller
// owns the source, selection, sort order, scroll policy and column slice.
type Table struct {
	Offset, Visible int
	Selected        uint64
	rows            map[host.WidgetID]uint64
	columns         []visibleColumn
	drag            struct {
		id                   host.WidgetID
		key                  uint64
		x, width, limit, dpi int32
	}
}

// Row returns the last frame's stable row key, or zero for a non-row hit.
func (t *Table) Row(id host.WidgetID) uint64 { return t.rows[id] }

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
	t.Visible = 0
	if t.drag.dpi != f.DPI {
		t.drag.id = 0
		t.drag.dpi = f.DPI
	}
	line := f.Px(28)
	top := b.Top + f.Px(32)
	if line <= 0 || top > b.Bottom || b.Right <= b.Left || len(cols) == 0 {
		return
	}
	f.Fill(b, f.Theme.CardSurface)
	f.Fill(rect(b.Left, b.Top, b.Right, top), f.Theme.Bar)
	// Leave every subsequent column its minimum when the viewport permits.
	minimum := func(c Column) int32 { return f.Px(min(32767, max(32, c.MinWidth))) }
	var reserve int64
	for _, c := range cols {
		reserve += int64(minimum(c))
	}
	x := b.Left
	for i, col := range cols {
		if x >= b.Right {
			break
		}
		reserve -= int64(minimum(col))
		room := max(int64(minimum(col)), int64(b.Right-x)-reserve)
		width := min(int32(room), f.Px(min(32767, max(32, col.MinWidth, col.Width))))
		if i == len(cols)-1 && col.Width == 0 {
			width = b.Right - x
		}
		r := rect(x, b.Top, min(b.Right, x+width), top)
		key := host.HashID(host.HashID(id, 1), col.Key)
		limit := int32(min(32767, (room*96+int64(f.DPI)/2)/int64(f.DPI)))
		c := visibleColumn{box: r, limit: limit, key: col.Key, header: host.HashID(key, 1)}
		hit := r
		if i < len(cols)-1 && r.Right < b.Right {
			hit.Right = max(x, r.Right-f.Px(7))
			c.grip = host.HashID(key, 2)
			st := f.Hit(c.grip, cmd, rect(hit.Right, b.Top, r.Right, top))
			ink := f.Theme.BorderStrong
			if st.Hovered || st.Focused || st.Pressed {
				ink = f.Theme.Accent
			}
			f.Fill(rect(r.Right-f.Px(4), b.Top+f.Px(6), r.Right-f.Px(3), top-f.Px(6)), ink)
		}
		paintDataHeader(f, hit, col.Label, col.Align, f.Hit(c.header, cmd, hit), col.Sort)
		t.columns = append(t.columns, c)
		x = r.Right
	}
	t.Visible = int((b.Bottom - top) / line)
	if t.Visible == 0 {
		return
	}
	first, end := ListRange(total, t.Offset, b.Bottom-top, line)
	t.Offset = first
	if first == end || src == nil {
		return
	}
	if t.rows == nil {
		t.rows = make(map[host.WidgetID]uint64, end-first)
	}
	scope := host.HashID(id, 2)
	for i := first; i < end; i++ {
		k := src.RowKey(i)
		rid := host.HashID(scope, k)
		t.rows[rid] = k
		r := rect(b.Left, top, b.Right, top+line)
		paintDataRow(f, r, i%2 != 0, k != 0 && t.Selected == k, f.Hit(rid, cmd, r))
		for j, c := range t.columns {
			paintDataCell(f, rect(c.box.Left, top, c.box.Right, top+line), src.CellText(i, c.key), cols[j].Align, cols[j].Muted)
		}
		top += line
	}
}
