package host

import (
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

type p18DragView struct {
	id, cmd      WidgetID
	command      CommandID
	blockDouble  bool
	startPress   PressInfo
	startOwnerOK bool
	moveOwnerOK  bool
	moveOwner    WidgetID
	activates    []Activation
	drags        int
	legacyDrags  int
	allowDrag    bool
}

func (v *p18DragView) Draw(f *Frame) {
	v.id = f.ID(1)
	v.command = 41
	f.Hit(v.id, v.command, f.Bounds)
	f.Fill(f.Bounds, f.Theme.PageCanvas)
}

func (v *p18DragView) Activate(w *Window, id WidgetID, cmd CommandID) {
	if id == v.id && cmd == v.command {
		v.activates = append(v.activates, w.Activation())
	}
}

func (v *p18DragView) Drag(w WidgetID, cmd CommandID, pt gfx.Point, start bool) bool {
	v.legacyDrags++
	return v.allowDrag
}

func (v *p18DragView) DragPress(w *Window, id WidgetID, cmd CommandID, pt gfx.Point, start bool) bool {
	v.drags++
	if start {
		v.startPress = w.PressInfo()
		_, _, v.startOwnerOK = w.DragOwner()
		if v.blockDouble && w.PressInfo().Double {
			return false
		}
		return v.allowDrag
	}
	v.moveOwner, _, v.moveOwnerOK = w.DragOwner()
	return true
}

func p18PointLP(pt gfx.Point) uintptr {
	return uintptr(uint16(int16(pt.X))) | uintptr(uint16(int16(pt.Y)))<<16
}

func TestP18DoubleClickReleaseActivatesOnce(t *testing.T) {
	var v *p18DragView
	err := Run(func(a *App) error {
		v = &p18DragView{blockDouble: true, allowDrag: true}
		w, err := a.Open(Options{Title: "P18 double", Width: 360, Height: 240}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		w.Invalidate()
		win32.Update(w.hwnd)
		h := w.hwnd
		pt := gfx.Point{X: 80, Y: 90}
		win32.Send(h, wmDouble, 1, p18PointLP(pt))
		if v.drags != 1 {
			t.Fatalf("drag press calls: %d want 1", v.drags)
		}
		// DragPressView start must have been used, not legacy DragView.
		if v.legacyDrags != 0 {
			t.Fatalf("host used legacy DragView: %d", v.legacyDrags)
		}
		if len(v.activates) != 0 {
			t.Fatalf("activated before release: %+v", v.activates)
		}
		if !v.startPress.Pointer || !v.startPress.Double || v.startPress.Widget != v.id || v.startPress.Command != v.command || v.startPress.Point != pt {
			t.Fatalf("start PressInfo = %+v", v.startPress)
		}
		win32.Send(h, wmUp, 0, p18PointLP(pt))
		if len(v.activates) != 1 {
			t.Fatalf("double click activations = %d want 1: %+v", len(v.activates), v.activates)
		}
		act := v.activates[0]
		if !act.Pointer || !act.Double || act.Point != pt {
			t.Fatalf("Activation = %+v", act)
		}
		if owner, cmd, ok := w.DragOwner(); ok || owner != 0 || cmd != 0 {
			t.Fatalf("drag owner after release = %x/%d/%v", owner, cmd, ok)
		}
		if p := w.PressInfo(); p != (PressInfo{}) {
			t.Fatalf("press info after release = %+v", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP18PressInfoModifiersAndDragOwnerCaptureLoss(t *testing.T) {
	err := Run(func(a *App) error {
		v := &p18DragView{allowDrag: true}
		w, err := a.Open(Options{Title: "P18 drag", Width: 360, Height: 240}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		w.Invalidate()
		win32.Update(w.hwnd)
		h := w.hwnd
		p0 := gfx.Point{X: 70, Y: 70}
		p1 := gfx.Point{X: 120, Y: 130}
		win32.Send(h, wmDown, 1|4|8, p18PointLP(p0))
		if v.drags != 1 || v.legacyDrags != 0 {
			t.Fatalf("drag protocol calls press=%d legacy=%d", v.drags, v.legacyDrags)
		}
		if !v.startPress.Pointer || !v.startPress.Ctrl || !v.startPress.Shift || v.startPress.Double {
			t.Fatalf("press modifiers = %+v", v.startPress)
		}
		if v.startOwnerOK {
			t.Fatal("DragOwner must be false inside start callback before claim")
		}
		owner, cmd, ok := w.DragOwner()
		if !ok || owner != v.id || cmd != v.command {
			t.Fatalf("drag owner = %x/%d/%v want %x/%d", owner, cmd, ok, v.id, v.command)
		}
		win32.Send(h, wmMoveMouse, 1, p18PointLP(p1))
		if !v.moveOwnerOK || v.moveOwner != v.id {
			t.Fatalf("move owner = %x/%v", v.moveOwner, v.moveOwnerOK)
		}
		win32.Send(h, wmCaptureChanged, 0, 0)
		if owner, cmd, ok := w.DragOwner(); ok || owner != 0 || cmd != 0 {
			t.Fatalf("capture loss owner = %x/%d/%v", owner, cmd, ok)
		}
		if p := w.PressInfo(); p != (PressInfo{}) {
			t.Fatalf("capture loss press = %+v", p)
		}
		win32.Send(h, wmUp, 0, p18PointLP(p1))
		if len(v.activates) != 0 {
			t.Fatalf("captured drag release activated: %+v", v.activates)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type p18LegacyView struct {
	id     WidgetID
	cmd    CommandID
	calls  []bool
	clicks int
	double int
}

func (v *p18LegacyView) Draw(f *Frame) {
	v.id = f.ID(1)
	v.cmd = 13
	f.Hit(v.id, v.cmd, f.Bounds)
}
func (v *p18LegacyView) Activate(w *Window, id WidgetID, cmd CommandID) {
	v.clicks++
	if w.Activation().Double {
		v.double++
	}
}
func (v *p18LegacyView) Drag(id WidgetID, cmd CommandID, pt gfx.Point, start bool) bool {
	v.calls = append(v.calls, start)
	return true
}

func TestP18LegacyDragViewStillReceivesDrag(t *testing.T) {
	err := Run(func(a *App) error {
		v := &p18LegacyView{}
		w, err := a.Open(Options{Title: "P18 legacy", Width: 300, Height: 200}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		w.Invalidate()
		win32.Update(w.hwnd)
		h := w.hwnd
		pt := gfx.Point{X: 60, Y: 70}
		win32.Send(h, wmDown, 1, p18PointLP(pt))
		win32.Send(h, wmMoveMouse, 1, p18PointLP(gfx.Point{X: 90, Y: 100}))
		win32.Send(h, wmUp, 0, p18PointLP(gfx.Point{X: 90, Y: 100}))
		if len(v.calls) != 3 || !v.calls[0] || v.calls[1] || v.calls[2] {
			t.Fatalf("legacy Drag calls = %v want [true false false]", v.calls)
		}
		if v.clicks != 0 || v.double != 0 {
			t.Fatalf("legacy drag also activated: clicks=%d double=%d", v.clicks, v.double)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type p18EditView struct {
	id        WidgetID
	buttonID  WidgetID
	edit      Edit
	activates []struct {
		cmd   CommandID
		shift bool
	}
}

func (v *p18EditView) Draw(f *Frame) {
	v.id = f.ID(7)
	v.buttonID = f.ID(8)
	box := gfx.Rect{Left: f.Px(20), Top: f.Px(50), Right: f.Px(220), Bottom: f.Px(78)}
	_, _ = f.Edit(v.id, &v.edit, box, f.Bounds)
	f.Hit(v.buttonID, 55, gfx.Rect{Left: f.Px(20), Top: f.Px(100), Right: f.Px(120), Bottom: f.Px(130)})
}
func (v *p18EditView) Activate(w *Window, id WidgetID, cmd CommandID) {
	a := w.Activation()
	v.activates = append(v.activates, struct {
		cmd   CommandID
		shift bool
	}{cmd, a.Shift})
}

func TestP18EditExplicitTabRouting(t *testing.T) {
	err := Run(func(a *App) error {
		v := &p18EditView{}
		v.edit.Value = "初始"
		v.edit.Tab = 77
		v.edit.RequestFocus()
		w, err := a.Open(Options{Title: "P18 tab", Width: 360, Height: 220}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		w.Invalidate()
		win32.Update(w.hwnd)
		s := w.children[v.id]
		if s == nil {
			t.Fatal("edit child not mounted")
		}
		if win32.Focus() != s.hwnd {
			t.Fatal("edit not focused")
		}
		h := s.hwnd
		win32.SetText(h, "新内容")
		win32.Send(h, wmKeyDown, 9, 0)
		if len(v.activates) != 1 || v.activates[0].cmd != 77 || v.activates[0].shift {
			t.Fatalf("explicit Tab activation = %+v", v.activates)
		}
		if v.edit.Value != "新内容" {
			t.Fatalf("Tab did not publish draft: %q", v.edit.Value)
		}
		if win32.Focus() != h || w.children[v.id] != s {
			t.Fatal("explicit Tab moved native focus away")
		}
		// Composition wins over explicit Tab routing.
		win32.Send(h, 0x10d, 0, 0)
		win32.Send(h, wmKeyDown, 9, 0)
		if len(v.activates) != 1 || !w.children[v.id].composing || win32.Focus() != h {
			t.Fatalf("Tab during composition routed: acts=%d composing=%v", len(v.activates), w.children[v.id].composing)
		}
		win32.Send(h, 0x10e, 0, 0)
		// Zero Tab keeps native traversal: move focus to button, no command.
		v.edit.Tab = 0
		win32.Send(h, wmKeyDown, 9, 0)
		if len(v.activates) != 1 {
			t.Fatalf("zero Tab activated command: %+v", v.activates)
		}
		if w.input.focus.id != v.buttonID {
			t.Fatalf("zero Tab focus = %x want button %x", w.input.focus.id, v.buttonID)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
