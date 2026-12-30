package widget

import (
	"errors"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

const (
	p18CmdSubmit host.CommandID = 201
	p18CmdCancel host.CommandID = 202
	p18CmdTab    host.CommandID = 203
)

type p18EditPage struct {
	t         Table
	cells     CellSelection
	editor    CellEditor
	src       *selGrid
	cols      []Column
	cmd       host.CommandID
	total     int
	applies   int
	actDouble int
	lastErr   error
}

func newP18EditPage() *p18EditPage {
	p := &p18EditPage{src: newSelGrid(), cols: selCols(), cmd: 210, total: 5}
	p.t.CellSelection = &p.cells
	p.t.Editor = &p.editor
	p.editor.Submit = p18CmdSubmit
	p.editor.Cancel = p18CmdCancel
	p.editor.Tab = p18CmdTab
	p.editor.Editable = func(_ uint64, col uint64) bool { return col == 2 || col == 4 }
	p.editor.Apply = func(target CellTarget, text string) error {
		p.applies++
		if text == "bad" {
			return errors.New("bad value")
		}
		p.src.text[target.Row][target.Column] = strings.Clone(text)
		return nil
	}
	return p
}

func (p *p18EditPage) Draw(f *host.Frame) {
	b := gfx.Rect{Left: f.Px(10), Top: f.Bounds.Top + f.Px(8), Right: f.Bounds.Right - f.Px(10), Bottom: f.Bounds.Bottom - f.Px(10)}
	p.t.Draw(f, f.ID(1), p.cmd, b, p.cols, p.total, p.src)
}

func (p *p18EditPage) DragPress(w *host.Window, id host.WidgetID, c host.CommandID, pt gfx.Point, start bool) bool {
	if c != p.cmd {
		return false
	}
	if p.t.Resize(p.cols, id, pt.X, start) {
		return true
	}
	return p.t.DragCellsWithPress(p.src, p.total, pt, start, w.PressInfo())
}

func (p *p18EditPage) Key(_ *host.Window, ev host.KeyEvent) bool {
	return p.t.Key(p.src, p.total, p.cols, ev)
}

func (p *p18EditPage) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	switch cmd {
	case p.cmd:
		a := w.Activation()
		if p.t.Header(id) != 0 {
			return
		}
		if p.t.Row(id) != 0 && a.Double {
			p.actDouble++
			row, col := p.t.CellAt(a.Point)
			if row != 0 && col != 0 {
				p.t.BeginEdit(p.src, p.total, p.cols, row, col)
			}
		}
	case p18CmdSubmit:
		if !p.t.SubmitEdit(p.src, p.total, p.cols) {
			p.lastErr = p.t.EditError()
		}
	case p18CmdCancel:
		p.t.CancelEdit()
	case p18CmdTab:
		if !p.t.TabEdit(w, p.src, p.total, p.cols, w.Activation().Shift) {
			p.lastErr = p.t.EditError()
		}
	}
}

func TestP18CellEditDoubleClickF2EnterEscTabAndValidation(t *testing.T) {
	p := newP18EditPage()
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 680, Height: 400}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() {
			w.Invalidate()
			win32.Update(h)
		}
		point := func(rowKey, col uint64) gfx.Point {
			r, ok := p.t.CellRect(rowKey, col)
			if !ok {
				t.Fatalf("cell %d/%d not visible", rowKey, col)
			}
			return centerRect(r)
		}
		click := func(pt gfx.Point) {
			win32.Send(h, 0x201, 1, lparamPt(pt))
			win32.Send(h, 0x202, 0, lparamPt(pt))
			draw()
		}
		draw()
		// Select column 1 first, then double-click column 2 in the same row:
		// editing must target the clicked column, not the old selection.
		r102, _ := p.t.CellRect(102, 1)
		if !p.t.SelectCellAt(p.src, p.total, centerRect(r102), false) {
			t.Fatal("select col1")
		}
		draw()
		pt := point(102, 2)
		win32.Send(h, 0x203, 1, lparamPt(pt))
		win32.Send(h, 0x202, 0, lparamPt(pt))
		draw()
		if p.actDouble != 1 || !p.t.Editing() {
			t.Fatalf("double click edit: acts=%d editing=%v err=%v", p.actDouble, p.t.Editing(), p.t.EditError())
		}
		if row, col := p.t.EditTarget(); row != 102 || col != 2 {
			t.Fatalf("double click target %d/%d want 102/2", row, col)
		}
		token1 := p.t.EditToken()
		if token1 == 0 {
			t.Fatal("missing draft token")
		}
		editH := win32.Focus()
		if editH == 0 || editH == h {
			t.Fatalf("native edit not focused: %#x", editH)
		}
		if got, want := win32.ControlText(editH), "含\t制表符"; got != want {
			t.Fatalf("initial edit text %q want %q", got, want)
		}
		// Invalid Enter keeps draft, error and native focus; source unchanged.
		win32.SetText(editH, "bad")
		win32.Send(editH, 0x100, 13, 0)
		if p.applies != 1 || !p.t.Editing() || p.t.EditError() == nil || win32.Focus() != editH {
			t.Fatalf("validation failure: applies=%d editing=%v err=%v focus=%#x want=%#x",
				p.applies, p.t.Editing(), p.t.EditError(), win32.Focus(), editH)
		}
		if win32.ControlText(editH) != "bad" || p.src.text[102][2] != "含\t制表符" {
			t.Fatalf("validation failure lost draft or wrote source: %q %q", win32.ControlText(editH), p.src.text[102][2])
		}
		// Valid Enter commits once and closes; duplicate submit is a no-op.
		win32.SetText(editH, "有效值")
		win32.Send(editH, 0x100, 13, 0)
		draw()
		if p.applies != 2 || p.t.Editing() || p.t.EditError() != nil || p.src.text[102][2] != "有效值" {
			t.Fatalf("valid commit: applies=%d editing=%v err=%v text=%q",
				p.applies, p.t.Editing(), p.t.EditError(), p.src.text[102][2])
		}
		if p.t.SubmitEdit(p.src, p.total, p.cols) {
			t.Fatal("duplicate submit reported success")
		}
		if p.applies != 2 {
			t.Fatalf("duplicate submit applied again: %d", p.applies)
		}

		// F2 starts; invalid non-editable column 1 is skipped by F2.
		if !p.t.SelectCellAt(p.src, p.total, point(103, 1), false) {
			t.Fatal("select non-editable")
		}
		draw()
		win32.Send(h, 0x100, 0x71, 0) // F2
		if p.t.Editing() {
			t.Fatal("F2 started editing a non-editable column")
		}
		if !p.t.SelectCellAt(p.src, p.total, point(103, 2), false) {
			t.Fatal("select editable")
		}
		draw()
		win32.Send(h, 0x100, 0x71, 0)
		draw()
		if !p.t.Editing() {
			t.Fatal("F2 did not start edit")
		}
		if row, col := p.t.EditTarget(); row != 103 || col != 2 {
			t.Fatalf("F2 target %d/%d", row, col)
		}
		editH = win32.Focus()
		if editH == 0 || editH == h {
			t.Fatalf("F2 edit focus %#x", editH)
		}
		// First Esc during IME cancels composition only; second Esc cancels draft.
		win32.Send(editH, 0x10d, 0, 0)
		win32.SetText(editH, "pin")
		win32.Send(editH, 0x100, 27, 0)
		if p.applies != 2 || !p.t.Editing() || p.t.EditError() != nil {
			t.Fatalf("first Esc during IME cancelled draft: applies=%d editing=%v err=%v", p.applies, p.t.Editing(), p.t.EditError())
		}
		win32.SetText(editH, "取消我")
		win32.Send(editH, 0x100, 27, 0)
		draw()
		if p.t.Editing() || p.applies != 2 || p.src.text[103][2] != "第一行\r\n第二行\n单行\r尾" {
			t.Fatalf("Esc cancel: editing=%v applies=%d text=%q", p.t.Editing(), p.applies, p.src.text[103][2])
		}

		// Tab commits and moves to next editable cell (skips col1), no wrap at end.
		if !p.t.SelectCellAt(p.src, p.total, point(101, 2), false) {
			t.Fatal("select row101 col2")
		}
		draw()
		win32.Send(h, 0x100, 0x71, 0)
		draw()
		editH = win32.Focus()
		if editH == 0 || editH == h || !p.t.Editing() {
			t.Fatalf("edit before Tab not active: %#x editing=%v", editH, p.t.Editing())
		}
		if token2 := p.t.EditToken(); token2 == token1 {
			t.Fatal("draft token did not advance")
		}
		win32.SetText(editH, "Tab值")
		win32.Send(editH, 0x100, 9, 0) // Tab
		draw()
		if p.applies != 3 || p.src.text[101][2] != "Tab值" {
			t.Fatalf("Tab commit: applies=%d text=%q", p.applies, p.src.text[101][2])
		}
		if row, col := p.t.EditTarget(); row != 101 || col != 4 || !p.t.Editing() {
			t.Fatalf("Tab next target %d/%d editing=%v", row, col, p.t.Editing())
		}
		// Shift+Tab moves back to previous editable cell (self cell col2).
		editH = win32.Focus()
		win32.SetText(editH, "10改")
		if !p.t.TabEdit(w, p.src, p.total, p.cols, true) {
			t.Fatalf("Shift+Tab failed: %v", p.t.EditError())
		}
		draw()
		if p.applies != 4 || p.src.text[101][4] != "10改" {
			t.Fatalf("Shift+Tab commit: applies=%d text=%q", p.applies, p.src.text[101][4])
		}
		if row, col := p.t.EditTarget(); row != 101 || col != 2 || !p.t.Editing() {
			t.Fatalf("Shift+Tab prev target %d/%d editing=%v", row, col, p.t.Editing())
		}
		// Tab at last cell commits and closes without wrapping.
		win32.Send(win32.Focus(), 0x100, 27, 0)
		draw()
		if !p.t.SelectCellAt(p.src, p.total, point(105, 4), false) {
			t.Fatal("select last cell")
		}
		draw()
		win32.Send(h, 0x100, 0x71, 0)
		draw()
		editH = win32.Focus()
		if editH == 0 || editH == h || !p.t.Editing() {
			t.Fatalf("last cell edit not active")
		}
		win32.SetText(editH, "50改")
		win32.Send(editH, 0x100, 9, 0)
		draw()
		if p.applies != 5 || p.t.Editing() || p.src.text[105][4] != "50改" {
			t.Fatalf("boundary Tab: applies=%d editing=%v text=%q", p.applies, p.t.Editing(), p.src.text[105][4])
		}

		// Focus loss cancels the draft without Apply write.
		if !p.t.SelectCellAt(p.src, p.total, point(105, 2), false) {
			t.Fatal("select focus-loss cell")
		}
		draw()
		win32.Send(h, 0x100, 0x71, 0)
		draw()
		editH = win32.Focus()
		if !p.t.Editing() || editH == 0 || editH == h {
			t.Fatal("focus-loss edit not active")
		}
		win32.SetText(editH, "未提交")
		click(point(101, 1))
		draw()
		if p.t.Editing() || p.applies != 5 || p.src.text[105][2] != "last" || p.t.EditError() != nil {
			t.Fatalf("focus loss wrote or left edit: editing=%v applies=%d text=%q err=%v",
				p.t.Editing(), p.applies, p.src.text[105][2], p.t.EditError())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestP18CellEditRechecksPermission(t *testing.T) {
	for _, op := range []string{"enter", "tab", "revalidate"} {
		p := newP18EditPage()
		if !p.t.BeginEdit(p.src, p.total, p.cols, p.src.RowKey(0), 2) {
			t.Fatal("open")
		}
		p.editor.Editable = func(uint64, uint64) bool { return false }
		switch op {
		case "enter":
			p.t.SubmitEdit(p.src, p.total, p.cols)
		case "tab":
			p.t.TabEdit(nil, p.src, p.total, p.cols, false)
		case "revalidate":
			p.t.revalidateCellEdit(p.src, p.total, p.cols)
		}
		if p.applies != 0 || p.editor.editing {
			t.Fatalf("%s kept or applied a read-only draft", op)
		}
	}
}
