package widget

import (
	"errors"
	"slices"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type TreeTableNode struct {
	Key      uint64
	Depth    int
	Expanded bool
	HasChild bool
}

type TreeTableRows interface {
	CellText(key uint64, column uint64) string
}

type treeTableRows struct {
	t *TreeTable
}

func (r treeTableRows) RowKey(i int) uint64 {
	if i < 0 || i >= len(r.t.visible) {
		return 0
	}
	return r.t.nodes[r.t.visible[i]].Key
}

func (r treeTableRows) CellText(i int, column uint64) string {
	if r.t.source == nil {
		return ""
	}
	return r.t.source.CellText(r.RowKey(i), column)
}

// TreeTable combines a Tree-shaped preorder source with Table's columns.
// It embeds Table for header, Resize, RowSelection, TSV and horizontal scroll.
type TreeTable struct {
	Table
	nodes         []TreeTableNode
	visible       []int
	index         map[uint64]int
	nodeHits      map[host.WidgetID]uint64
	firstCol      uint64
	toggleCmd     host.CommandID
	source        TreeTableRows
	view          gfx.Rect
	wheel         int
	toggleScopeID host.WidgetID
}

func (t *TreeTable) hasChild(i int) bool {
	if t.nodes[i].HasChild {
		return true
	}
	return i+1 < len(t.nodes) && t.nodes[i+1].Depth > t.nodes[i].Depth
}

func (t *TreeTable) rebuild() {
	t.visible = t.visible[:0]
	hiddenBelow := -1
	for i, n := range t.nodes {
		if hiddenBelow >= 0 && n.Depth > hiddenBelow {
			continue
		}
		hiddenBelow = -1
		t.visible = append(t.visible, i)
		if !n.Expanded && t.hasChild(i) {
			hiddenBelow = n.Depth
		}
	}
	// Bound visible high-water retention: collapse to empty drops the slice,
	// severe shrink copies into an exact-sized slice to release old buckets.
	n := len(t.visible)
	if n == 0 {
		t.visible = nil
	} else if n < cap(t.visible)/4 {
		next := make([]int, n)
		copy(next, t.visible)
		t.visible = next
	}
}

// Reset snapshots nodes and rebuilds the flattened visible index once.
func (t *TreeTable) Reset(nodes []TreeTableNode) error {
	if t == nil {
		return errors.New("winui: missing tree table")
	}
	index := make(map[uint64]int, len(nodes))
	for i, n := range nodes {
		if n.Depth < 0 || i == 0 && n.Depth != 0 || i > 0 && n.Depth > nodes[i-1].Depth+1 {
			return errors.New("winui: invalid tree table depth")
		}
		if n.Key == 0 {
			return errors.New("winui: invalid tree table key")
		}
		if _, dup := index[n.Key]; dup {
			return errors.New("winui: duplicate tree table key")
		}
		index[n.Key] = i
	}
	t.nodes = slices.Clone(nodes)
	t.index = index
	// Drop hit entries from a previous tree so stale IDs never resolve before Draw.
	clear(t.nodeHits)
	clear(t.Table.rows)
	t.visible = t.visible[:0]
	t.Table.Offset = 0
	if _, ok := index[t.Table.Selected]; !ok {
		t.Table.Selected = 0
	}
	t.rebuild()
	return nil
}

func (t *TreeTable) Count() int { return len(t.visible) }

// Toggle flips an expandable node and rebuilds the visible index. HasChild
// permits toggling before asynchronous children arrive.
func (t *TreeTable) Toggle(key uint64) bool {
	if t == nil {
		return false
	}
	i, ok := t.index[key]
	if !ok || !t.hasChild(i) {
		return false
	}
	t.nodes[i].Expanded = !t.nodes[i].Expanded
	t.rebuild()
	return true
}

func (t *TreeTable) Node(id host.WidgetID) uint64 {
	if t == nil {
		return 0
	}
	if k := t.Table.Row(id); k != 0 {
		return k
	}
	return t.nodeHits[id]
}

// Rows returns the current visible-index view for Table.SelectRow/TSV.
func (t *TreeTable) Rows() TableRows { return treeTableRows{t} }

func (t *TreeTable) Wheel(pt gfx.Point, delta int) bool {
	if t == nil || delta == 0 || !pointIn(t.view, pt) {
		return false
	}
	t.wheel += delta
	steps := t.wheel / 120
	if steps == 0 {
		return false
	}
	t.wheel -= steps * 120
	maxOff := max(0, len(t.visible)-t.Table.Visible)
	old := t.Table.Offset
	t.Table.Offset = max(0, min(maxOff, old-steps*3))
	return t.Table.Offset != old
}

func (t *TreeTable) paintFirstCell(f *host.Frame, cell TableCell) bool {
	if cell.Column != t.firstCol {
		return false
	}
	i, ok := t.index[cell.Row]
	if !ok {
		return true
	}
	n := t.nodes[i]
	c, px := f.Theme, f.Px
	pad, step, slot := px(6), px(16), px(18)
	r := cell.Rect
	width := r.Right - r.Left
	if step <= 0 || width < pad+slot || r.Bottom-r.Top < px(8) {
		return true
	}
	// Bound before multiplying so absurd depths cannot overflow.
	maxDepth := int((width - pad - slot) / step)
	if maxDepth < 0 {
		return true
	}
	depth := min(max(0, n.Depth), maxDepth)
	r.Left += pad + int32(depth)*step
	arrow := rect(r.Left, r.Top, r.Left+slot, r.Bottom)
	ink := c.Text
	if cell.Selected {
		ink = c.AccentText
	}
	if t.hasChild(i) {
		icon := c.Muted
		if cell.Selected {
			icon = c.AccentText
		}
		if t.toggleCmd != 0 {
			wid := host.HashID(t.toggleScope(), n.Key)
			st := f.Hit(wid, t.toggleCmd, arrow)
			t.nodeHits[wid] = n.Key
			f.Cursor(arrow, host.CursorHand)
			if st.Hovered || st.Focused || st.Pressed {
				icon = c.Accent
			}
		}
		glyph := gfx.GlyphChevronRight
		if n.Expanded {
			glyph = gfx.GlyphChevronDown
		}
		f.Raster.Glyph(f.DC, arrow, glyph, icon)
	}
	r.Left += slot
	text := ""
	if t.source != nil {
		text = t.source.CellText(n.Key, cell.Column)
	}
	f.Text(r, gfx.FontBody, ink, text, gfx.AlignLeft)
	return true
}

func (t *TreeTable) toggleScope() host.WidgetID { return t.toggleScopeID }

// Draw reuses Table.Draw for header, columns, resizing and row selection; the
// first column is custom-painted with hierarchy indentation and toggle hits.
func (t *TreeTable) Draw(f *host.Frame, id host.WidgetID, cmd, toggleCmd host.CommandID, b gfx.Rect, cols []Column, src TreeTableRows) {
	if t == nil || f == nil {
		return
	}
	t.source = src
	t.toggleCmd = toggleCmd
	t.view = b
	t.toggleScopeID = host.HashID(id, 3)
	t.firstCol = 0
	for _, c := range cols {
		if !c.Hidden {
			t.firstCol = c.Key
			break
		}
	}
	if t.nodeHits == nil {
		t.nodeHits = make(map[host.WidgetID]uint64)
	} else {
		clear(t.nodeHits)
	}
	t.Table.PaintCell = func(f *host.Frame, cell TableCell) bool { return t.paintFirstCell(f, cell) }
	t.Table.Draw(f, id, cmd, b, cols, len(t.visible), treeTableRows{t})
}
