package widget

import (
	"errors"
	"fmt"
	"strings"
)

// ColumnFilterMode selects how a ColumnFilter matches a cell's text.
type ColumnFilterMode uint8

const (
	// FilterContains matches cells containing Text. An empty Text in this
	// mode is an unset/cleared condition and imposes no restriction.
	FilterContains ColumnFilterMode = iota
	// FilterExact matches cells equal to Text. An empty Text matches only
	// cells whose text is empty.
	FilterExact
)

// ColumnFilter is one pre-compilable condition on a stable column key.
// CaseSensitive applies to both contains and exact modes.
type ColumnFilter struct {
	Column        uint64
	Text          string
	Mode          ColumnFilterMode
	CaseSensitive bool
}

// ErrTableFilterInvalid reports a malformed filter definition.
var ErrTableFilterInvalid = errors.New("winui: invalid column filter")

type compiledColumnFilter struct {
	column        uint64
	text          string
	folded        string
	mode          ColumnFilterMode
	caseSensitive bool
}

// ColumnFilterSet is a compiled, immutable set of conditions combined with
// AND. Build it with CompileColumnFilters once per query state, then pass it to
// TableView.ResetFiltered on each rebuild; Match never recompiles a condition
// and never runs during Draw.
type ColumnFilterSet struct {
	filters []compiledColumnFilter
}

// CompileColumnFilters validates and pre-compiles filters. Conditions whose
// column key is zero or whose mode is unknown fail with ErrTableFilterInvalid
// and return an empty set. FilterContains with empty Text is omitted (unset);
// FilterExact with empty Text remains active to match empty cells.
func CompileColumnFilters(filters []ColumnFilter) (ColumnFilterSet, error) {
	var out ColumnFilterSet
	if len(filters) == 0 {
		return out, nil
	}
	out.filters = make([]compiledColumnFilter, 0, len(filters))
	for _, f := range filters {
		if f.Column == 0 {
			return ColumnFilterSet{}, fmt.Errorf("%w: column key must be nonzero", ErrTableFilterInvalid)
		}
		switch f.Mode {
		case FilterContains:
			if f.Text == "" {
				continue
			}
			cf := compiledColumnFilter{
				column: f.Column, text: f.Text, mode: f.Mode, caseSensitive: f.CaseSensitive,
			}
			if !f.CaseSensitive {
				cf.folded = strings.ToLower(f.Text)
			}
			out.filters = append(out.filters, cf)
		case FilterExact:
			cf := compiledColumnFilter{
				column: f.Column, text: f.Text, mode: f.Mode, caseSensitive: f.CaseSensitive,
			}
			if !f.CaseSensitive {
				cf.folded = strings.ToLower(f.Text)
			}
			out.filters = append(out.filters, cf)
		default:
			return ColumnFilterSet{}, fmt.Errorf("%w: unsupported mode %d", ErrTableFilterInvalid, f.Mode)
		}
	}
	return out, nil
}

// Empty reports whether no condition restricts rows.
func (s ColumnFilterSet) Empty() bool { return len(s.filters) == 0 }

// Len returns the number of active conditions.
func (s ColumnFilterSet) Len() int { return len(s.filters) }

// Clear releases all conditions. It is safe on a nil receiver.
func (s *ColumnFilterSet) Clear() {
	if s != nil {
		s.filters = nil
	}
}

// Match reports whether the source row at index satisfies every condition.
// A nil source or invalid index matches false. The caller supplies an index
// from the same source used for ResetFiltered; this function never scans rows.
func (s ColumnFilterSet) Match(src TableRows, index int) bool {
	if len(s.filters) == 0 {
		return src != nil && index >= 0
	}
	if src == nil || index < 0 {
		return false
	}
	for _, f := range s.filters {
		text := src.CellText(index, f.column)
		switch f.mode {
		case FilterContains:
			if f.caseSensitive {
				if !strings.Contains(text, f.text) {
					return false
				}
			} else if !strings.Contains(strings.ToLower(text), f.folded) {
				return false
			}
		case FilterExact:
			if f.caseSensitive {
				if text != f.text {
					return false
				}
			} else if !strings.EqualFold(text, f.text) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// ResetFiltered filters and stably sorts a source into v by reusing
// TableView.Reset. All ColumnFilterSet conditions are ANDed with the optional
// keep predicate and evaluated in source index order. A nil/empty compile set
// and nil keep preserve the old Reset behavior, including the zero-allocation
// identity path. Pagination is reset by Reset and can be reapplied with Page;
// Draw only reads the selected page and never executes filtering.
func (v *TableView) ResetFiltered(src TableRows, total int, filters ColumnFilterSet, keep func(index int) bool, compare func(a, b int) int) {
	if len(filters.filters) == 0 {
		v.Reset(src, total, keep, compare)
		return
	}
	pred := func(index int) bool {
		if keep != nil && !keep(index) {
			return false
		}
		return filters.Match(src, index)
	}
	v.Reset(src, total, pred, compare)
}
