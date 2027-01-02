package widget

// Read-only UIA accessibility metadata for drawn Table instances.
// Uses only current visible rows/columns and stable row keys already collected
// during the last Table.Draw: zero CellText calls and zero RowKey calls per tree
// build, O(visible rows x visible columns + column count) work, never O(total rows).
// Cell names come ONLY from caller-supplied explicit labels (or safe index labels),
// never from CellText business body values.

import (
	"fmt"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// TableAccessibilityLabels provides optional explicit safe label callbacks.
// Nil callbacks fall back to deterministic index labels ("行 N", "单元格 行N 列M")
// that contain coordinates only and never read business cell text.
type TableAccessibilityLabels struct {
	RowName    func(viewRow int, rowKey uint64) string
	CellName   func(viewRow int, colPos int, rowKey, colKey uint64) string
	HeaderName func(col Column) string
}

// AccessibilityTreeNodes builds fragment tree nodes for a drawn Table:
// table (Grid metadata) -> [header container -> header items] and
// table (Grid) -> row -> [cell (GridItem metadata)].
//
// Semantics:
//   - Grid.RowCount = total passed to Draw (current logical/filtered row count).
//   - Grid.ColumnCount = count of non-hidden entries in cols.
//   - GridItem.Row = absolute view row index (0..total-1) in current sorted/filtered order.
//   - GridItem.Column = 0-based ordinal among non-hidden columns in current cols order
//     (hidden columns excluded; reorder updates ordinals consistently with GetItem).
//   - Only rows and cells drawn in the last frame are emitted; offscreen cells are not
//     materialized. Names never include CellText output.
func (t *Table) AccessibilityTreeNodes(tableID, parentID host.WidgetID, name string, enabled bool, cols []Column, total int, labels TableAccessibilityLabels) []host.AccessibilityTreeNode {
	if t == nil || tableID == 0 || t.view.Right <= t.view.Left || t.view.Bottom <= t.view.Top {
		return nil
	}
	if name == "" {
		name = "表格"
	}
	// A column update between Draw and publication invalidates the old
	// geometry. Never index a shorter slice or attach an old ID to a new label.
	for _, vc := range t.columns {
		if vc.index < 0 || vc.index >= len(cols) || cols[vc.index].Key != vc.key || cols[vc.index].Hidden {
			return nil
		}
	}
	totalVisibleCols := 0
	for i := range cols {
		if !cols[i].Hidden {
			totalVisibleCols++
		}
	}

	// Deterministic visible row order by view index without new Table struct fields.
	rows := make([]visibleRow, 0, len(t.rows))
	minIndex := int(^uint(0) >> 1)
	for _, vr := range t.rows {
		rows = append(rows, vr)
		if vr.index < minIndex {
			minIndex = vr.index
		}
	}
	if len(rows) > 1 {
		ordered := make([]visibleRow, len(rows))
		for _, vr := range rows {
			slot := vr.index - minIndex
			if slot >= 0 && slot < len(ordered) {
				ordered[slot] = vr
			}
		}
		// Compact empty slots if duplicate indices ever occurred.
		compact := ordered[:0]
		for _, vr := range ordered {
			if vr.key != 0 {
				compact = append(compact, vr)
			}
		}
		rows = compact
	}

	headerBottom := t.body.Top
	if len(t.columns) > 0 {
		headerBottom = t.columns[0].box.Bottom
	}
	if headerBottom <= t.view.Top {
		headerBottom = min(t.view.Bottom, t.view.Top+max(t.line, int32(1)))
	}

	out := make([]host.AccessibilityTreeNode, 0, 2+len(t.columns)+len(rows)*(1+len(t.columns)))
	out = append(out, host.AccessibilityTreeNode{
		ID: tableID, ParentID: parentID, Role: host.AccessibilityRoleTable,
		Name: name, Enabled: enabled, Focusable: enabled, Rect: t.view,
		Grid: &host.AccessibilityGridMeta{RowCount: max(0, total), ColumnCount: totalVisibleCols},
	})

	// Header row and visible header items.
	headerID := host.HashID(tableID, 101)
	out = append(out, host.AccessibilityTreeNode{
		ID: headerID, ParentID: tableID, Role: host.AccessibilityRoleHeader,
		Name: "表头", Enabled: enabled, Rect: gfx.Rect{Left: t.view.Left, Top: t.view.Top, Right: t.view.Right, Bottom: headerBottom},
	})
	for _, vc := range t.columns {
		col := cols[vc.index]
		hname := col.Label
		if labels.HeaderName != nil {
			hname = labels.HeaderName(col)
		}
		r := gfx.Rect{Left: vc.box.Left, Top: t.view.Top, Right: vc.box.Right, Bottom: headerBottom}
		out = append(out, host.AccessibilityTreeNode{
			ID: vc.header, ParentID: headerID, Role: host.AccessibilityRoleHeaderItem, Focusable: true,
			Name: hname, Enabled: enabled, Rect: r,
			PositionInSet: vc.colPos + 1, SizeOfSet: totalVisibleCols,
		})
	}

	rowScope := host.HashID(tableID, 2) // Same scope as Table.Draw and keyboard hit targets.
	for _, vr := range rows {
		rr := gfx.Rect{Left: t.body.Left, Top: vr.top, Right: t.body.Right, Bottom: vr.top + t.line}
		rr = rectIntersection(rr, t.body)
		if rr.Right <= rr.Left || rr.Bottom <= rr.Top {
			continue
		}
		rowID := host.HashID(rowScope, vr.key)
		rname := fmt.Sprintf("行 %d", vr.index+1)
		if labels.RowName != nil {
			rname = labels.RowName(vr.index, vr.key)
		}
		out = append(out, host.AccessibilityTreeNode{
			ID: rowID, ParentID: tableID, Role: host.AccessibilityRoleRow, Focusable: true,
			Name: rname, Enabled: enabled, Rect: rr,
			PositionInSet: vr.index + 1, SizeOfSet: max(0, total),
		})
		for _, vc := range t.columns {
			cr := gfx.Rect{Left: vc.box.Left, Top: vr.top, Right: vc.box.Right, Bottom: vr.top + t.line}
			cr = rectIntersection(cr, t.body)
			if cr.Right <= cr.Left || cr.Bottom <= cr.Top {
				continue
			}
			cname := fmt.Sprintf("单元格 行%d 列%d", vr.index+1, vc.colPos+1)
			if labels.CellName != nil {
				cname = labels.CellName(vr.index, vc.colPos, vr.key, vc.key)
			}
			out = append(out, host.AccessibilityTreeNode{
				ID: host.HashID(rowID, vc.key), ParentID: rowID, Role: host.AccessibilityRoleCell,
				Name: cname, Enabled: enabled, Rect: cr,
				PositionInSet: vc.colPos + 1, SizeOfSet: totalVisibleCols,
				GridItem: &host.AccessibilityGridItemMeta{
					Row: vr.index, Column: vc.colPos,
					RowSpan: 1, ColumnSpan: 1, GridID: tableID,
				},
			})
		}
	}
	return out
}

func rectIntersection(a, b gfx.Rect) gfx.Rect {
	l, t := max(a.Left, b.Left), max(a.Top, b.Top)
	r, bt := min(a.Right, b.Right), min(a.Bottom, b.Bottom)
	if r <= l || bt <= t {
		return gfx.Rect{}
	}
	return gfx.Rect{Left: l, Top: t, Right: r, Bottom: bt}
}
