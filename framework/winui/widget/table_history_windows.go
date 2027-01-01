package widget

import "strings"

const (
	// DefaultTableHistorySteps and DefaultTableHistoryBytes bound one
	// caller-owned TableHistory when MaxSteps/MaxBytes are zero/non-positive.
	DefaultTableHistorySteps = 64
	DefaultTableHistoryBytes = 1 << 20
)

type tableHistoryEntry struct {
	Version uint64
	Edits   []TableBatchEdit
	Hints   []int
	Bytes   int64
}

// TableHistory is a caller-owned bounded undo/redo stack for batch edits of
// one table. It is not global and not goroutine-safe: mutate it on the UI
// thread. Each entry stores only stable row/column keys, expected old values,
// new values and a version; it never stores the source table or input text.
// Stored strings are cloned so entries cannot retain a large paste buffer or a
// source cell's backing substring.
type TableHistory struct {
	MaxSteps int
	MaxBytes int
	undo     []tableHistoryEntry
	redo     []tableHistoryEntry
	bytes    int64
}

// Clear releases both stacks and all retained strings. The caller invokes it
// on source replacement and window close.
func (h *TableHistory) Clear() {
	if h == nil {
		return
	}
	h.undo = nil
	h.redo = nil
	h.bytes = 0
}

// ClearRedo drops only redo entries, used when a non-batch commit occurs
// (for example a single-cell CellEditor.Apply). It is a no-op on nil.
func (h *TableHistory) ClearRedo() {
	if h == nil || len(h.redo) == 0 {
		return
	}
	for i := range h.redo {
		h.bytes -= h.redo[i].Bytes
		h.redo[i] = tableHistoryEntry{}
	}
	h.redo = nil
	if h.bytes < 0 {
		h.bytes = 0
	}
}

// UndoSteps and RedoSteps report the bounded stack lengths.
func (h *TableHistory) UndoSteps() int {
	if h == nil {
		return 0
	}
	return len(h.undo)
}

func (h *TableHistory) RedoSteps() int {
	if h == nil {
		return 0
	}
	return len(h.redo)
}

func (h *TableHistory) CanUndo() bool { return h.UndoSteps() > 0 }
func (h *TableHistory) CanRedo() bool { return h.RedoSteps() > 0 }

// Bytes returns the bounded retained byte count of both stacks.
func (h *TableHistory) Bytes() int64 {
	if h == nil {
		return 0
	}
	return h.bytes
}

func (h *TableHistory) limits() (int, int64) {
	steps, maxBytes := DefaultTableHistorySteps, int64(DefaultTableHistoryBytes)
	if h == nil {
		return steps, maxBytes
	}
	if h.MaxSteps > 0 {
		steps = h.MaxSteps
	}
	if h.MaxBytes > 0 {
		maxBytes = int64(h.MaxBytes)
	}
	return steps, maxBytes
}

// historyEntryBytes is an intentionally conservative accounting: per-edit
// metadata plus both strings. It saturates instead of overflowing on 386.
func historyEntryBytes(edits []TableBatchEdit) int64 {
	const overhead, perEdit = int64(80), int64(56)
	total := overhead
	for _, e := range edits {
		total += perEdit + int64(len(e.Old)) + int64(len(e.New))
		if total < 0 || total > 1<<62 {
			return 1 << 62
		}
	}
	return total
}

func cloneBatchEdits(edits []TableBatchEdit, hints []int) ([]TableBatchEdit, []int) {
	out := make([]TableBatchEdit, len(edits))
	for i, e := range edits {
		out[i] = TableBatchEdit{
			Row: e.Row, Column: e.Column,
			Old: strings.Clone(e.Old), New: strings.Clone(e.New),
		}
	}
	nextHints := make([]int, len(edits))
	for i := range nextHints {
		nextHints[i] = -1
		if i < len(hints) && hints[i] >= 0 {
			nextHints[i] = hints[i]
		}
	}
	return out, nextHints
}

// push records one successful batch. A new commit always clears redo first.
// If the new record alone exceeds MaxBytes it cannot be represented safely, so
// all history is cleared rather than leaving an undo path that skips it.
func (h *TableHistory) push(version uint64, edits []TableBatchEdit, hints []int) bool {
	if h == nil {
		return false
	}
	h.ClearRedo()
	steps, maxBytes := h.limits()
	size := historyEntryBytes(edits)
	if size > maxBytes || steps <= 0 {
		h.Clear()
		return false
	}
	cloned, nextHints := cloneBatchEdits(edits, hints)
	entry := tableHistoryEntry{
		Version: version,
		Edits:   cloned,
		Hints:   nextHints,
		Bytes:   size,
	}
	h.undo = append(h.undo, entry)
	h.bytes += entry.Bytes
	for len(h.undo) > steps || h.bytes > maxBytes {
		if len(h.undo) == 0 {
			break
		}
		h.bytes -= h.undo[0].Bytes
		copy(h.undo, h.undo[1:])
		h.undo[len(h.undo)-1] = tableHistoryEntry{}
		h.undo = h.undo[:len(h.undo)-1]
	}
	if h.bytes < 0 {
		h.bytes = 0
	}
	return true
}

func (h *TableHistory) peekUndo() (tableHistoryEntry, bool) {
	if h == nil || len(h.undo) == 0 {
		return tableHistoryEntry{}, false
	}
	return h.undo[len(h.undo)-1], true
}

func (h *TableHistory) peekRedo() (tableHistoryEntry, bool) {
	if h == nil || len(h.redo) == 0 {
		return tableHistoryEntry{}, false
	}
	return h.redo[len(h.redo)-1], true
}

func (h *TableHistory) commitUndo(hints []int) {
	if h == nil || len(h.undo) == 0 {
		return
	}
	entry := h.undo[len(h.undo)-1]
	h.undo[len(h.undo)-1] = tableHistoryEntry{}
	h.undo = h.undo[:len(h.undo)-1]
	for i := range entry.Hints {
		if i < len(hints) && hints[i] >= 0 {
			entry.Hints[i] = hints[i]
		}
	}
	h.redo = append(h.redo, entry)
}

func (h *TableHistory) commitRedo(hints []int) {
	if h == nil || len(h.redo) == 0 {
		return
	}
	entry := h.redo[len(h.redo)-1]
	h.redo[len(h.redo)-1] = tableHistoryEntry{}
	h.redo = h.redo[:len(h.redo)-1]
	for i := range entry.Hints {
		if i < len(hints) && hints[i] >= 0 {
			entry.Hints[i] = hints[i]
		}
	}
	h.undo = append(h.undo, entry)
}
