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
type KeyValueEditor struct {
	Rows    []KeyValueRow
	nextID  uint64
	rowHits map[host.WidgetID]uint64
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
		used := make(map[uint64]bool, len(e.Rows))
		for _, row := range e.Rows {
			used[row.ID] = true
		}
		for e.nextID = 1; used[e.nextID]; e.nextID++ {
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

// Draw renders every row followed by an add button. Pass the same viewport
// from ScrollView.Draw; every native edit is clipped to it. addCmd, toggleCmd
// and deleteCmd are distinct caller commands. In Activate resolve the hit
// with Row(id) and call Toggle or Remove for the corresponding command.
func (e *KeyValueEditor) Draw(f *host.Frame, id host.WidgetID, addCmd, toggleCmd, deleteCmd host.CommandID, r, viewport gfx.Rect) error {
	if e == nil {
		return errors.New("winui: missing key value editor")
	}
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return nil
	}
	if id == 0 || addCmd == 0 || toggleCmd == 0 || deleteCmd == 0 {
		return errors.New("winui: key value editor requires widget id and three commands")
	}
	px := f.Px
	e.rowHits = make(map[host.WidgetID]uint64, len(e.Rows)*4)
	seen := make(map[uint64]bool, len(e.Rows))
	for _, row := range e.Rows {
		if row.ID == 0 || seen[row.ID] {
			return errors.New("winui: key value rows require unique nonzero IDs")
		}
		seen[row.ID] = true
	}
	rowH, gap, addH := e.rowHeight(f), e.rowGap(f), e.addHeight(f)
	f.PushID(uint64(id))
	defer f.PopID()
	y := r.Top
	var firstErr error
	f.WithClip(viewport, func() {
		for i := range e.Rows {
			row := &e.Rows[i]
			f.PushID(row.ID)
			cbID := f.ID(1)
			keyID := f.ID(2)
			valID := f.ID(3)
			delID := f.ID(4)
			e.rowHits[cbID], e.rowHits[keyID], e.rowHits[valID], e.rowHits[delID] = row.ID, row.ID, row.ID, row.ID
			rowR := rect(r.Left, y, r.Right, y+rowH)
			checkR := rect(rowR.Left, rowR.Top, min(rowR.Right, rowR.Left+px(26)), rowR.Bottom)
			CheckBox(f, cbID, toggleCmd, checkR, "", row.Enabled, false)
			delW := min(px(56), max(px(30), (rowR.Right-rowR.Left)/5))
			delR := rect(rowR.Right-delW, rowR.Top, rowR.Right, rowR.Bottom)
			Button(f, delID, deleteCmd, delR, "删除", 0)
			bodyLeft := checkR.Right + px(8)
			bodyRight := delR.Left - px(6)
			fieldGap := px(6)
			fieldW := max(0, (bodyRight-bodyLeft-fieldGap)/2)
			keyR := rect(bodyLeft, rowR.Top, bodyLeft+fieldW, rowR.Bottom)
			valR := rect(keyR.Right+fieldGap, rowR.Top, bodyRight, rowR.Bottom)
			if _, err := TextFieldIn(f, keyID, &row.Key, keyR, viewport); err != nil && firstErr == nil {
				firstErr = err
			}
			if _, err := TextFieldIn(f, valID, &row.Value, valR, viewport); err != nil && firstErr == nil {
				firstErr = err
			}
			f.PopID()
			y += rowH + gap
		}
		addID := f.ID(1)
		addR := rect(r.Left, y, min(r.Left+px(118), r.Right), y+addH)
		Button(f, addID, addCmd, addR, "+ 添加行", 0)
	})
	return firstErr
}
