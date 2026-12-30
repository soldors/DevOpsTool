package widget

import "slices"

// TableView is a reusable index over a caller-owned TableRows. Build it on
// data or query changes, not during Draw. The zero value is an empty view.
type TableView struct {
	src                   TableRows
	indices               []int
	count, offset, length int
}

// Reset filters source indices and then stably sorts them. compare returns a
// negative, zero or positive result and may compare multiple columns. Passing
// two nil functions provides identity order without allocating an index.
// Keep the source stable until the next Reset.
func (v *TableView) Reset(src TableRows, total int, keep func(index int) bool, compare func(a, b int) int) {
	if src == nil || total <= 0 {
		*v = TableView{}
		return
	}
	indices := v.indices[:0]
	if keep != nil || compare != nil {
		for i := range total {
			if keep == nil || keep(i) {
				indices = append(indices, i)
			}
		}
		total = len(indices)
		if compare != nil {
			slices.SortStableFunc(indices, compare)
		}
		// Bound capacity hysteresis: empty results drop the array, and results
		// below one quarter of capacity get an exact-sized copy so the old
		// backing array is actually released (not merely re-sliced).
		if total == 0 {
			indices = nil
		} else if total < cap(indices)/4 {
			next := make([]int, total)
			copy(next, indices)
			indices = next
		}
	} else {
		indices = nil
	}
	*v = TableView{src: src, indices: indices, count: total, length: total}
}

// Page selects a subrange of the filtered result. Nonpositive limits include
// all remaining rows. Page(0,0) restores the full result without rebuilding.
func (v *TableView) Page(offset, limit int) {
	v.offset = max(0, min(offset, v.count))
	v.length = v.count - v.offset
	if limit > 0 {
		v.length = min(v.length, limit)
	}
}

// Count returns the filtered row count before pagination.
func (v *TableView) Count() int { return v.count }

// Len returns the number of rows to pass to Table.Draw for this page.
func (v *TableView) Len() int { return v.length }

// SourceIndex returns the original index for a page row or -1 if out of bounds.
func (v *TableView) SourceIndex(index int) int {
	if index < 0 || index >= v.length {
		return -1
	}
	index += v.offset
	if v.indices != nil {
		return v.indices[index]
	}
	return index
}

func (v *TableView) RowKey(index int) uint64 {
	if i := v.SourceIndex(index); i >= 0 {
		return v.src.RowKey(i)
	}
	return 0
}

func (v *TableView) CellText(index int, column uint64) string {
	if i := v.SourceIndex(index); i >= 0 {
		return v.src.CellText(i, column)
	}
	return ""
}
