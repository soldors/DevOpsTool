package widget

import (
	"math"
	"slices"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// ColumnState is the serializable portion of a column. Slice order is display order.
type ColumnState struct {
	Key    uint64
	Width  int32
	Hidden bool
}

// SaveColumns takes an independent snapshot. Applications choose where to store it.
func SaveColumns(cols []Column) []ColumnState {
	out := make([]ColumnState, len(cols))
	for i, c := range cols {
		out[i] = ColumnState{Key: c.Key, Width: c.Width, Hidden: c.Hidden}
	}
	return out
}

// RestoreColumns applies a snapshot atomically. Removed keys are ignored;
// columns introduced after the snapshot retain their defaults and follow it.
func RestoreColumns(cols []Column, states []ColumnState) bool {
	byKey := make(map[uint64]Column, len(cols))
	for _, c := range cols {
		if c.Key == 0 || byKey[c.Key].Key != 0 {
			return false
		}
		byKey[c.Key] = c
	}
	out := make([]Column, 0, len(cols))
	seen := make(map[uint64]bool, len(states))
	for _, s := range states {
		if s.Key == 0 || seen[s.Key] || s.Width < 0 || s.Width > 32767 {
			return false
		}
		seen[s.Key] = true
		if c, ok := byKey[s.Key]; ok {
			c.Width, c.Hidden = s.Width, s.Hidden
			out = append(out, c)
		}
	}
	for _, c := range cols {
		if !seen[c.Key] {
			out = append(out, c)
		}
	}
	copy(cols, out)
	return true
}

// MoveColumn moves key to an absolute zero-based index (including hidden columns).
func MoveColumn(cols []Column, key uint64, to int) bool {
	if key == 0 || to < 0 || to >= len(cols) {
		return false
	}
	from := slices.IndexFunc(cols, func(c Column) bool { return c.Key == key })
	if from < 0 {
		return false
	}
	c := cols[from]
	if from < to {
		copy(cols[from:to], cols[from+1:to+1])
	} else {
		copy(cols[to+1:from+1], cols[to:from])
	}
	cols[to] = c
	return true
}

// Reorder claims a header drag through host.DragView and updates cols when
// crossing a visible header midpoint. Enable explicitly (e.g. in layout
// mode) because claimed header drags suppress click-to-sort activation.
func (t *Table) Reorder(cols []Column, id host.WidgetID, x int32, start bool) bool {
	key := t.Header(id)
	if id == 0 || key == 0 {
		return false
	}
	if start {
		return true
	}
	from := slices.IndexFunc(t.columns, func(c visibleColumn) bool { return c.key == key })
	to := from
	for i, c := range t.columns {
		mid := c.box.Left + (c.box.Right-c.box.Left)/2
		if i < from && x < mid {
			to = i
			break
		}
		if i > from && x >= mid {
			to = i
		}
	}
	if to != from {
		// A second move can arrive before the frame has caught up.
		dest := t.columns[to]
		if dest.index < len(cols) && cols[dest.index].Key == dest.key {
			MoveColumn(cols, key, dest.index)
		}
	}
	return true
}

// In fit mode reserve the remaining minimum widths as before. In horizontal
// mode compute overflow in physical pixels, so rounding cannot hide the end
// of the final column at fractional DPIs.
func (t *Table) layoutColumns(f *host.Frame, b gfx.Rect, cols []Column) {
	minimum := func(c Column) int32 { return f.Px(min(32767, max(32, c.MinWidth))) }
	preferred := func(c Column) int32 { return f.Px(min(32767, max(32, c.MinWidth, c.Width))) }
	last := -1
	var reserve, content int64
	for i, c := range cols {
		if c.Hidden {
			continue
		}
		last = i
		reserve += int64(minimum(c))
		content += int64(preferred(c))
	}
	view := int64(b.Right) - int64(b.Left)
	var shift int64
	if t.Horizontal && content > view {
		overflow := content - view
		t.MaxScrollX = int32(min(math.MaxInt32, (overflow*96+int64(f.DPI)-1)/int64(f.DPI)))
		t.ScrollX = max(0, min(t.ScrollX, t.MaxScrollX))
		shift = min(overflow, (int64(t.ScrollX)*int64(f.DPI)+48)/96)
	} else {
		t.ScrollX = 0
	}
	x, cut := int64(b.Left), int64(b.Left)
	frozen := t.Frozen
	t.frozenUsed = 0
	colPos := 0
	for i, c := range cols {
		if c.Hidden {
			continue
		}
		rank := colPos
		colPos++
		if x-shift >= int64(b.Right) {
			break
		}
		reserve -= int64(minimum(c))
		width := int64(preferred(c))
		limit := int32(32767)
		left, clip := x, cut
		if !t.Horizontal {
			room := max(int64(minimum(c)), int64(b.Right)-x-reserve)
			width = min(width, room)
			limit = int32(min(32767, (room*96+int64(f.DPI)/2)/int64(f.DPI)))
		} else if frozen > 0 && x+width <= int64(b.Right)-int64(f.Px(32)) {
			// Always leave a scrollable strip on narrow viewports.
			frozen--
			cut = x + width
			t.frozenUsed++
		} else {
			frozen = 0
			left -= shift
		}
		if i == last && c.Width == 0 {
			width = max(width, int64(b.Right)-x)
		}
		x += width
		right := min(left+width, int64(b.Right))
		left = max(clip, left)
		if left >= right {
			continue
		}
		t.columns = append(t.columns, visibleColumn{
			box:   rect(int32(left), b.Top, int32(right), b.Bottom),
			index: i, colPos: rank, key: c.Key, width: int32(width), limit: limit,
		})
	}
}
