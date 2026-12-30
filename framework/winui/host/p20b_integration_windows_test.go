package host

import (
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

func TestP20CloseDiscardsComposition(t *testing.T) {
	v := newP20MatrixView()
	v.edit.Value = "committed"
	v.edit.RequestFocus()
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "IME", Width: 400, Height: 230}, v)
		if err != nil {
			return err
		}
		p20DrawNow(w)
		h := w.children[p20EditID].hwnd
		win32.SetFocus(h)
		win32.Send(h, 0x10d, 0, 0)
		win32.Send(h, 0x10f, 0, 8)
		win32.SetText(h, "draft")
		if v.edit.Value != "committed" || win32.Focus() != h {
			t.Fatal("invalid composition setup")
		}
		w.Close()
		return nil
	})
	if err != nil || v.edit.Value != "committed" || v.submitCalls+v.cancelCalls != 0 {
		t.Fatalf("teardown changed committed value: %q, %v", v.edit.Value, err)
	}
}
func TestP22RecheckCloseButtonReachable(t *testing.T) {
	work := gfx.Rect{Right: 1280, Bottom: 720}
	m := MonitorArea{Bounds: work, WorkArea: work, DPI: 96}
	p := Placement{Left: 950, Top: 10, Width: 600, Height: 400}
	if got, ok := RecheckWindowPlacement(p, []MonitorArea{m}, 0, 0); !ok || got.Left != 680 {
		t.Fatalf("close button off screen: %+v", got)
	}
	m2 := m
	m2.Bounds.Left, m2.Bounds.Right = 1280, 2560
	m2.WorkArea = m2.Bounds
	if _, ok := RecheckWindowPlacement(p, []MonitorArea{m, m2}, 0, 0); ok {
		t.Fatal("moved a window straddling two available displays")
	}
}

func TestP20CandidateUsesFocusedCaret(t *testing.T) {
	err := Run(func(a *App) error {
		v := newP20MatrixView()
		v.edit.RequestFocus()
		w, err := a.Open(Options{Title: "Candidates", Width: 400, Height: 240}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		for _, dpi := range []int32{96, 144, 192, 96} {
			w.changeDPI(dpi)
			p20DrawNow(w)
			h := w.children[p20EditID].hwnd
			win32.SetFocus(h)
			if w.IMECandidateBounds(100, 40).Available {
				t.Fatal("anchor outside composition")
			}
			win32.Send(h, 0x10d, 0, 0)
			got := w.IMECandidateBounds(100, 40)
			caret, origin, ok := win32.EditCaret(h)
			if !ok || !got.Available || got.X != int64(origin.X)+int64(caret.Left) || got.Y != int64(origin.Y)+int64(caret.Bottom) {
				t.Fatalf("dpi=%d anchor %+v caret=%+v origin=%+v ok=%v", dpi, got, caret, origin, ok)
			}
			win32.Send(h, wmKeyDown, 27, 0)
			if w.IMECandidateBounds(100, 40).Available {
				t.Fatal("anchor after Esc")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP22DisplayChangeRechecksOnceWithoutActivation(t *testing.T) {
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "Placement", Width: 400, Height: 240}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		defer w.Close()
		w.drain()
		_, work := win32.WorkArea(w.hwnd)
		r := win32.Rect{Left: work.Right + 30000, Top: work.Bottom + 20000, Right: work.Right + 30400, Bottom: work.Bottom + 20240}
		win32.Place(w.hwnd, r)
		before := win32.Bounds(w.hwnd)
		focus := win32.Focus()
		win32.Send(w.hwnd, 0x1a, 0, 0)
		if w.placementQueued {
			t.Fatal("unrelated setting moved a window")
		}
		win32.Send(w.hwnd, 0x7e, 32, 0)
		win32.Send(w.hwnd, 0x1a, 0x2f, 0)
		if !w.placementQueued || len(w.queue) != 1 || win32.Bounds(w.hwnd) != before {
			t.Fatal("expected one deferred recheck")
		}
		w.drain()
		if w.placementQueued || win32.Bounds(w.hwnd) == before || win32.Focus() != focus {
			t.Fatal("missed recovery or changed focus")
		}
		win32.Place(w.hwnd, r)
		win32.Send(w.hwnd, 0x1a, 0x2f, 0)
		w.Hide()
		b := win32.Bounds(w.hwnd)
		w.drain()
		if win32.IsWindowVisible(w.hwnd) || win32.Bounds(w.hwnd) != b {
			t.Fatal("queued recovery touched hidden window")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP20TwoWindowCandidateIsolation(t *testing.T) {
	err := Run(func(a *App) error {
		var windows [2]*Window
		for i, dpi := range []int32{96, 192} {
			v := newP20MatrixView()
			v.edit.RequestFocus()
			w, err := a.Open(Options{Title: "IME", Width: 450, Height: 270}, v)
			if err != nil {
				return err
			}
			defer w.Close()
			windows[i] = w
			w.changeDPI(dpi)
			p20DrawNow(w)
		}
		for i := range windows {
			w := windows[i]
			h := w.children[p20EditID].hwnd
			win32.SetFocus(h)
			win32.Send(h, 0x10d, 0, 0)
			got := w.IMECandidateBounds(120, 40)
			caret, origin, ok := win32.EditCaret(h)
			if !ok || !got.Available || got.X != int64(origin.X)+int64(caret.Left) || windows[1-i].IMECandidateBounds(120, 40).Available {
				t.Fatalf("bad anchor for %d: %+v", i, got)
			}
		}
		windows[1].Hide()
		if windows[1].IMECandidateBounds(120, 40).Available {
			t.Fatal("hidden window returned anchor")
		}
		windows[1].Close()
		if windows[1].IMECandidateBounds(120, 40).Available {
			t.Fatal("closed window returned anchor")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type reentrantSemantics struct {
	plainP20View
	window *Window
	calls  int
}

func (v *reentrantSemantics) AccessibilityContent() AccessibilityContent {
	if v.window != nil {
		v.calls++
		if v.calls == 1 {
			v.window.ensureA11yRootProvider()
		}
	}
	return AccessibilityContent{WindowName: "state", Enabled: true}
}

func TestP20ReentrantRootQuery(t *testing.T) {
	v := &reentrantSemantics{}
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "UIA", Width: 400, Height: 240}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		w.invalidateAccessibility()
		v.window = w
		w.finishAccessibilityFrame(w.hwnd)
		v.window = nil
		return nil
	})
	if err != nil || v.calls != 1 {
		t.Fatalf("nested root reads %d, %v", v.calls, err)
	}
}
