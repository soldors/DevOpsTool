package widget

import (
	"slices"
	"strings"

	"github.com/soldors/winui/host"
)

// RowSelection holds stable keys, not screen positions. Cached indices are
// hints only: validate them against the current TableRows before use.
type RowSelection struct {
	keys        map[uint64]int
	anchor      uint64
	anchorIndex int
}

func (s *RowSelection) Clear()                   { *s = RowSelection{} }
func (s *RowSelection) Count() int               { return len(s.keys) }
func (s *RowSelection) Contains(key uint64) bool { _, ok := s.keys[key]; return ok }

func (t *Table) selected(key uint64) bool {
	if t.Selection != nil {
		return t.Selection.Contains(key)
	}
	return key != 0 && key == t.Selected
}

func findKey(src TableRows, total int, key uint64, hint int) int {
	if key == 0 {
		return -1
	}
	if hint >= 0 && hint < total && src.RowKey(hint) == key {
		return hint
	}
	for i := range total {
		if src.RowKey(i) == key {
			return i
		}
	}
	return -1
}

// SelectRow handles a row hit. Plain clicks replace the selection, Ctrl
// toggles a key, Shift selects a range in current source order and Ctrl+Shift
// adds a range. If filtering removed the anchor, start a new range here.
func (t *Table) SelectRow(id host.WidgetID, src TableRows, total int, ctrl, shift bool) bool {
	r, ok := t.rows[id]
	if !ok || src == nil {
		return false
	}
	index := findKey(src, total, r.key, r.index)
	if index < 0 {
		return false
	}
	s := t.Selection
	if s == nil {
		t.Selected = r.key
		return true
	}
	if !ctrl {
		// After a large range, a plain click must not keep a million
		// buckets alive for every subsequent one-row replacement.
		if len(s.keys) > 1024 && !shift {
			s.keys = nil
		} else {
			clear(s.keys)
		}
	}
	if s.keys == nil {
		s.keys = make(map[uint64]int)
	}
	if shift {
		anchor := findKey(src, total, s.anchor, s.anchorIndex)
		if anchor >= 0 {
			s.anchorIndex = anchor
			for i := min(anchor, index); i <= max(anchor, index); i++ {
				s.keys[src.RowKey(i)] = i
			}
			return true
		}
	}
	s.anchor, s.anchorIndex = r.key, index
	if ctrl && !shift && s.Contains(r.key) {
		delete(s.keys, r.key)
	} else {
		s.keys[r.key] = index
	}
	return true
}

// TSV returns selected rows in current source order for Window.CopyText.
// Hidden columns and keys absent from this source are skipped. Exports
// preserve tabs and line breaks inside quoted cells. No selection returns "".
func (t *Table) TSV(src TableRows, total int, cols []Column, header bool) string {
	if src == nil || total <= 0 || (t.Selection == nil && t.Selected == 0) || (t.Selection != nil && t.Selection.Count() == 0) {
		return ""
	}
	var out strings.Builder
	writeRow := func(index int) {
		first := true
		for _, c := range cols {
			if c.Hidden {
				continue
			}
			if !first {
				out.WriteByte('\t')
			}
			first = false
			text := c.Label
			if index >= 0 {
				text = src.CellText(index, c.Key)
			}
			if strings.ContainsAny(text, "\t\r\n\"") {
				out.WriteByte('"')
				out.WriteString(strings.ReplaceAll(text, "\"", "\"\""))
				out.WriteByte('"')
			} else {
				out.WriteString(text)
			}
		}
		if !first {
			out.WriteString("\r\n")
		}
	}
	write := func(i int) {
		if header && out.Len() == 0 {
			writeRow(-1)
		}
		writeRow(i)
	}
	// Sparse selections in large views only need their original indices.
	// For dense selections or stale indices prefer one linear traversal.
	if s := t.Selection; s != nil && len(s.keys) <= total/4 {
		indices := make([]int, 0, len(s.keys))
		for key, hint := range s.keys {
			if hint < 0 || hint >= total || src.RowKey(hint) != key {
				break
			}
			indices = append(indices, hint)
		}
		if len(indices) == len(s.keys) {
			slices.Sort(indices)
			for _, i := range indices {
				write(i)
			}
			return out.String()
		}
	}
	for i := range total {
		if t.selected(src.RowKey(i)) {
			write(i)
			if t.Selection == nil {
				break
			}
		}
	}
	return out.String()
}
