package widget

import (
	"errors"
	"slices"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// KeyValueRow is one editable key/value pair. ID is a stable primary key;
// never derive it from the row index.
type KeyValueRow struct {
	ID      uint64
	Enabled bool
	Key     host.Edit
	Value   host.Edit
}

// KeyValueEditor owns a list of key/value rows and their hit-to-row map.
// Only rows intersecting the current viewport (plus at most one row of
// overscan on each side and the active row) are mounted.
type KeyValueEditor struct {
	Rows     []KeyValueRow
	nextID   uint64
	rowHits  map[host.WidgetID]uint64
	seen     map[uint64]bool
	hitHint  int
	seenHint int

	activeRow uint64
	activeID  host.WidgetID
}

func (e *KeyValueEditor) rowHeight(f *host.Frame) int32 { return f.Px(34) }

func (e *KeyValueEditor) rowGap(f *host.Frame) int32 { return f.Px(4) }

func (e *KeyValueEditor) addHeight(f *host.Frame) int32 { return f.Px(30) }

// Height returns the content height Draw needs inside a ScrollView.
func (e *KeyValueEditor) Height(f *host.Frame) int32 {
	if e == nil || f == nil {
		return 0
	}
	n := int32(len(e.Rows))
	if n == 0 {
		return e.addHeight(f)
	}
	return n*(e.rowHeight(f)+e.rowGap(f)) + e.addHeight(f)
}

func (e *KeyValueEditor) nextRowID() uint64 {
	// Rows can be replaced or extended by the caller between Add calls.
	for _, row := range e.Rows {
		e.nextID = max(e.nextID, row.ID)
	}
	e.nextID++
	if e.nextID == 0 {
		e.seen = p16ResetMap(e.seen, &e.seenHint, len(e.Rows))
		for _, row := range e.Rows {
			e.seen[row.ID] = true
		}
		for e.nextID = 1; e.seen[e.nextID]; e.nextID++ {
		}
	}
	return e.nextID
}

// Add appends a blank enabled row with a fresh stable ID.
func (e *KeyValueEditor) Add() uint64 {
	if e == nil {
		return 0
	}
	id := e.nextRowID()
	e.Rows = append(e.Rows, KeyValueRow{ID: id, Enabled: true})
	return id
}

func (e *KeyValueEditor) indexOf(id uint64) int {
	if e == nil || id == 0 {
		return -1
	}
	for i := range e.Rows {
		if e.Rows[i].ID == id {
			return i
		}
	}
	return -1
}

// Toggle flips the matching row's Enabled flag.
func (e *KeyValueEditor) Toggle(id uint64) bool {
	i := e.indexOf(id)
	if i < 0 {
		return false
	}
	e.Rows[i].Enabled = !e.Rows[i].Enabled
	return true
}

// Remove deletes a row by stable ID. Other row IDs remain unchanged.
func (e *KeyValueEditor) Remove(id uint64) bool {
	i := e.indexOf(id)
	if i < 0 {
		return false
	}
	e.Rows = slices.Delete(e.Rows, i, i+1)
	return true
}

// Delete is an alias for Remove.
func (e *KeyValueEditor) Delete(id uint64) bool { return e.Remove(id) }

// Row resolves a hit WidgetID produced by Draw to its stable row ID.
func (e *KeyValueEditor) Row(id host.WidgetID) uint64 {
	if e == nil {
		return 0
	}
	return e.rowHits[id]
}

// Draw renders the rows intersecting viewport (with one row of overscan on
// each side, plus the active row when needed) followed by an add button.
// Pass the same viewport from ScrollView.Draw; every native edit is clipped to
// it. addCmd, toggleCmd and deleteCmd are distinct caller commands. In
// Activate resolve the hit with Row(id) and call Toggle or Remove for the
// corresponding command.
func (e *KeyValueEditor) Draw(f *host.Frame, id host.WidgetID, addCmd, toggleCmd, deleteCmd host.CommandID, r, viewport gfx.Rect) error {
	if e == nil {
		return errors.New("winui: missing key value editor")
	}
	// Focus may have changed since the previous Draw. Resolve the new
	// native target before recycling the previous frame's hit map.
	focus := f.FocusedEditID()
	if focus == 0 || focus != e.activeID {
		e.activeRow, e.activeID = e.rowHits[focus], focus
	}
	clear(e.rowHits)
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return nil
	}
	if id == 0 || addCmd == 0 || toggleCmd == 0 || deleteCmd == 0 {
		return errors.New("winui: key value editor requires widget id and three commands")
	}
	n := len(e.Rows)
	e.seen = p16ResetMap(e.seen, &e.seenHint, n)
	activeIdx := -1
	for i := range e.Rows {
		row := &e.Rows[i]
		if row.ID == e.activeRow {
			activeIdx = i
		}
		if row.ID == 0 || e.seen[row.ID] {
			return errors.New("winui: key value rows require unique nonzero IDs")
		}
		e.seen[row.ID] = true
	}
	if activeIdx < 0 {
		e.activeRow, e.activeID = 0, 0
	}
	rowH, gap, addH := e.rowHeight(f), e.rowGap(f), e.addHeight(f)
	step := rowH + gap
	clip := intersectField(viewport, f.ClipBounds())
	// ScrollView has already translated r to client coordinates.
	visible := intersectField(r, clip)
	first, last := p16VisibleRows(r, visible, rowH, gap, n)
	start, end := max(0, first-1), min(n, last+1)
	wantHits := max(16, (end-start+2)*8)
	e.rowHits = p16ResetMap(e.rowHits, &e.hitHint, wantHits)

	f.PushID(uint64(id))
	defer f.PopID()
	y := r.Top + int32(n)*step
	var firstErr error
	drawRow := func(i int) {
		row := &e.Rows[i]
		rowTop := r.Top + int32(i)*step
		rowR := rect(r.Left, rowTop, r.Right, rowTop+rowH)
		clickable := i >= first && i < last && rowR.Right > visible.Left && rowR.Left < visible.Right &&
			rowR.Bottom > visible.Top && rowR.Top < visible.Bottom
		f.PushID(row.ID)
		cbID := f.ID(1)
		keyID := f.ID(2)
		valID := f.ID(3)
		delID := f.ID(4)
		if clickable {
			e.rowHits[cbID], e.rowHits[keyID], e.rowHits[valID], e.rowHits[delID] = row.ID, row.ID, row.ID, row.ID
		}
		checkR := rect(rowR.Left, rowR.Top, min(rowR.Right, rowR.Left+f.Px(26)), rowR.Bottom)
		CheckBox(f, cbID, toggleCmd, checkR, "", row.Enabled, false)
		delW := min(f.Px(56), max(f.Px(30), (rowR.Right-rowR.Left)/5))
		delR := rect(rowR.Right-delW, rowR.Top, rowR.Right, rowR.Bottom)
		Button(f, delID, deleteCmd, delR, "删除", 0)
		bodyLeft := checkR.Right + f.Px(8)
		bodyRight := delR.Left - f.Px(6)
		fieldGap := f.Px(6)
		fieldW := max(0, (bodyRight-bodyLeft-fieldGap)/2)
		keyR := rect(bodyLeft, rowR.Top, bodyLeft+fieldW, rowR.Bottom)
		valR := rect(keyR.Right+fieldGap, rowR.Top, bodyRight, rowR.Bottom)
		_, kerr := TextFieldIn(f, keyID, &row.Key, keyR, viewport)
		if kerr != nil && firstErr == nil {
			firstErr = kerr
		}
		_, verr := TextFieldIn(f, valID, &row.Value, valR, viewport)
		if verr != nil && firstErr == nil {
			firstErr = verr
		}
		f.PopID()
	}
	f.WithClip(viewport, func() {
		for i := start; i < end; i++ {
			drawRow(i)
		}
		if activeIdx >= 0 && (activeIdx < start || activeIdx >= end) {
			drawRow(activeIdx)
		}
		addR := rect(r.Left, y, min(r.Left+f.Px(118), r.Right), y+addH)
		Button(f, f.ID(1), addCmd, addR, "+ 添加行", 0)
	})
	return firstErr
}
