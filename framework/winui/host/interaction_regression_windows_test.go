package host

import (
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
)

func TestEditIMECompositionLifecycle(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		p := &submitPage{editPage: v}
		w.view = p
		v.e.Submit = 42
		v.e.Cancel = 43
		v.e.RequestFocus()
		v.redraw(t, w)
		if win32.Focus() != h {
			t.Fatal("edit did not receive focus")
		}
		s := w.children[v.id]
		win32.SetText(h, "旧值")
		if v.e.Value != "旧值" {
			t.Fatalf("initial committed text %q", v.e.Value)
		}

		win32.Send(h, 0x10d, 0, 0) // WM_IME_STARTCOMPOSITION
		if !s.composing {
			t.Fatal("START did not enter composition")
		}
		win32.Send(h, 0x10f, 0, 8) // WM_IME_COMPOSITION, GCS_COMPSTR
		win32.SetText(h, "pin")
		v.redraw(t, w)
		if !s.composing || v.e.Value != "旧值" || win32.ControlText(h) != "pin" {
			t.Fatalf("pre-edit leaked: composing=%v value=%q text=%q", s.composing, v.e.Value, win32.ControlText(h))
		}
		win32.Send(h, wmKeyDown, 13, 0)
		win32.Send(h, 0x102, 13, 0)
		if p.calls != 0 {
			t.Fatal("Enter submitted during composition")
		}
		win32.Send(h, wmKeyDown, 9, 0)
		if win32.Focus() != h || w.input.focus.id != v.id || !s.composing {
			t.Fatal("Tab stole focus during composition")
		}
		win32.Send(h, wmKeyDown, 27, 0)
		if s.composing || p.calls != 0 || v.e.Value != "旧值" || win32.ControlText(h) != "旧值" {
			t.Fatalf("Escape published cancelled pre-edit: model=%q text=%q", v.e.Value, win32.ControlText(h))
		}

		win32.Send(h, 0x10d, 0, 0)
		win32.Send(h, 0x10f, 0, 0x800) // result without a fresh COMPSTR
		win32.SetText(h, "拼音")
		win32.Send(h, 0x10e, 0, 0)
		if s.composing || v.e.Value != "拼音" {
			t.Fatalf("END did not publish result: composing=%v value=%q", s.composing, v.e.Value)
		}
		win32.Send(h, 0xb1, 2, 2)
		win32.Send(h, 0x102, '字', 0)
		if v.e.Value != "拼音字" {
			t.Fatalf("WM_CHAR after END produced %q", v.e.Value)
		}
		win32.Send(h, wmKeyDown, 13, 0)
		win32.Send(h, 0x102, 13, 0)
		if p.calls != 1 || p.text != "拼音字" || p.got.command != 42 {
			t.Fatalf("single-line submit after IME: calls=%d text=%q got=%+v", p.calls, p.text, p.got)
		}

		// Standalone RESULT without START must not latch composition state,
		// and the native edit text must remain authoritative.
		win32.SetText(h, "单独")
		win32.Send(h, 0x10f, 0, 0x800)
		if s.composing || v.e.Value != "单独" {
			t.Fatal("standalone result latched composition")
		}

		// Losing focus clears composition and publishes the native text.
		win32.Send(h, 0x10d, 0, 0)
		win32.SetText(h, "失焦前")
		win32.SetFocus(w.hwnd)
		if s.composing || v.e.Value != win32.ControlText(h) {
			t.Fatalf("focus loss left composition: composing=%v value=%q text=%q", s.composing, v.e.Value, win32.ControlText(h))
		}

		// Unmounting during composition must not publish the pre-edit text;
		// remount restores only the last committed value.
		win32.SetFocus(h)
		win32.Send(h, 0x10d, 0, 0)
		win32.SetText(h, "卸载前")
		before := v.e.Value
		v.skip = true
		w.Invalidate()
		win32.Update(w.hwnd)
		if len(w.children) != 0 || v.e.Value != before {
			t.Fatalf("unmount published pre-edit: children=%d value=%q", len(w.children), v.e.Value)
		}
		v.skip = false
		if s2 := v.redraw(t, w); win32.ControlText(s2.hwnd) != before {
			t.Fatalf("remount text %q want %q", win32.ControlText(s2.hwnd), before)
		}
	})
}

func TestEditMultilineMonoAndPlaceholder(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, _ uintptr) {
		v.e = Edit{Multiline: true, Monospace: true, Placeholder: "第一行\nKEY=1"}
		for _, dpi := range []int32{96, 144, 192} {
			w.changeDPI(dpi)
			s := v.redraw(t, w)
			if got := win32.Send(s.hwnd, 0x31, 0, 0); got == 0 || got != w.fonts.Font(gfx.FontMono).Primary {
				t.Fatalf("wrong mono font at %d DPI", dpi)
			}
			img := w.Snapshot()
			if img == nil {
				t.Fatal("missing snapshot")
			}
			ink := func(y0, y1 int32) bool {
				for y := y0; y < y1; y++ {
					for x := v.box.Left + w.px(2); x < v.box.Left+w.px(86); x++ {
						c := img.RGBAAt(int(x), int(v.box.Top+y))
						if gfx.RGB(c.R, c.G, c.B) != w.options.Theme.Search {
							return true
						}
					}
				}
				return false
			}
			if !ink(w.px(3), w.px(15)) || !ink(w.px(21), w.px(36)) {
				t.Fatalf("missing multiline cue at %d DPI", dpi)
			}
			if !win32.SetText(s.hwnd, "A=1\r\nB=2") || v.e.Value != "A=1\r\nB=2" {
				t.Fatal("multiline model missed WM_SETTEXT")
			}
			win32.SetText(s.hwnd, "")
		}
	})
}

type tabChainPage struct {
	e0, e1               Edit
	id0, id1, btnID      WidgetID
	show0, show1         bool
	showButton, disabled bool
	clicks               int
}

func (v *tabChainPage) Draw(f *Frame) {
	if v.show0 {
		v.id0 = f.ID(1)
		_, _ = f.Edit(v.id0, &v.e0, fBounds(f, 20, 50, 220, 74), f.Bounds)
	}
	if v.show1 {
		v.id1 = f.ID(2)
		_, _ = f.Edit(v.id1, &v.e1, fBounds(f, 20, 82, 220, 106), f.Bounds)
	}
	if v.showButton && !v.disabled {
		v.btnID = f.ID(3)
		f.Hit(v.btnID, 5, fBounds(f, 20, 114, 160, 144))
	}
}

func (v *tabChainPage) Activate(*Window, WidgetID, CommandID) { v.clicks++ }

func fBounds(f *Frame, x, y, r, b int32) gfx.Rect {
	return gfx.Rect{Left: f.Px(x), Top: f.Px(y), Right: f.Px(r), Bottom: f.Px(b)}
}

func TestEditTabOrderHiddenRemoved(t *testing.T) {
	err := Run(func(a *App) error {
		v := &tabChainPage{show0: true, show1: true, showButton: true}
		w, err := a.Open(Options{Width: 400, Height: 240}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		v.e0.RequestFocus()
		w.Invalidate()
		w.changeDPI(192)
		if w.Snapshot() == nil {
			t.Fatal("missing tab frame")
		}
		h0, h1 := w.children[v.id0].hwnd, w.children[v.id1].hwnd
		if win32.Focus() != h0 || w.input.focus.id != v.id0 {
			t.Fatal("initial edit focus")
		}
		win32.Send(h0, wmKeyDown, 9, 0)
		if win32.Focus() != h1 || w.input.focus.id != v.id1 {
			t.Fatal("Tab did not move to second edit")
		}
		win32.Send(h1, wmKeyDown, 9, 0)
		if w.input.focus.id != v.btnID || win32.Focus() != w.hwnd {
			t.Fatal("Tab did not reach drawn button")
		}
		win32.Send(w.hwnd, wmKeyDown, 9, 0)
		if win32.Focus() != h0 || w.input.focus.id != v.id0 {
			t.Fatal("Tab did not wrap to first edit")
		}
		w.input.tab(true)
		if w.input.focus.id != v.btnID {
			t.Fatal("Shift+Tab order from first")
		}
		w.focusTarget()
		w.input.tab(true)
		if w.input.focus.id != v.id1 {
			t.Fatal("Shift+Tab order from button")
		}
		w.focusTarget()
		if win32.Focus() != h1 {
			t.Fatal("Shift focus")
		}
		v.show1 = false
		w.Invalidate()
		w.Snapshot()
		if w.children[v.id1] != nil || w.input.focus.id != 0 {
			t.Fatal("removed focus target not cleared")
		}
		win32.Send(w.hwnd, wmKeyDown, 9, 0)
		if w.input.focus.id != v.id0 || win32.Focus() != h0 {
			t.Fatal("Tab fallback after focus loss")
		}
		v.show1 = true
		w.Invalidate()
		w.Snapshot()
		v.e1.RequestFocus()
		w.Invalidate()
		w.Snapshot()
		if win32.Focus() != w.children[v.id1].hwnd {
			t.Fatal("second edit did not focus")
		}
		v.show1 = false
		w.Invalidate()
		w.Snapshot()
		if w.input.focus.id != 0 || win32.Focus() != w.hwnd {
			t.Fatal("unmounted focused edit fallback")
		}
		win32.Send(w.hwnd, wmKeyDown, 9, 0)
		if w.input.focus.id != v.id0 {
			t.Fatal("fallback tab target")
		}
		v.disabled = true
		w.Invalidate()
		w.Snapshot()
		for _, r := range w.input.regions {
			if r.who.id == v.btnID {
				t.Fatal("disabled target stayed in tab regions")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type overlayRouteView struct {
	id   WidgetID
	rect gfx.Rect
	got  []CommandID
	hide bool
}

func (v *overlayRouteView) Draw(f *Frame) {
	if v.hide {
		return
	}
	v.id = f.ID(1)
	v.rect = fBounds(f, 30, 60, 220, 100)
	f.Fill(v.rect, f.Theme.CardSurface)
	f.Hit(v.id, 7, v.rect)
}
func (v *overlayRouteView) Activate(_ *Window, _ WidgetID, c CommandID) { v.got = append(v.got, c) }

type routingOverlay struct {
	cover gfx.Rect
	cmd   CommandID
}

func (o *routingOverlay) DrawOverlay(f *Frame, anchor gfx.Rect) gfx.Rect {
	o.cover = fBounds(f, 20, 50, 240, 130)
	f.Hit(f.ID(1), o.cmd, o.cover)
	return o.cover
}

func TestOverlayBlocksUnderlyingAndRestoresFocus(t *testing.T) {
	err := Run(func(a *App) error {
		v := &overlayRouteView{}
		w, err := a.Open(Options{Width: 400, Height: 260}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		w.changeDPI(192)
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatal("missing route frame")
		}
		ov := &routingOverlay{cmd: 22}
		if !w.OpenOverlay(v.id, ov) || w.Snapshot() == nil {
			t.Fatal("overlay did not open")
		}
		pt := uintptr(w.px(100)) | uintptr(w.px(80))<<16
		win32.Send(w.hwnd, 0x201, 1, pt)
		win32.Send(w.hwnd, 0x202, 0, pt)
		w.Snapshot()
		if len(v.got) != 1 || v.got[0] != 22 {
			t.Fatalf("covered click routed %v", v.got)
		}
		if w.overlay.view != nil || w.input.focus != (target{id: v.id, command: 7}) {
			t.Fatal("overlay close did not restore anchor focus")
		}
		if !w.OpenOverlay(v.id, ov) || w.Snapshot() == nil {
			t.Fatal("overlay reopen")
		}
		win32.Send(w.hwnd, wmKeyDown, 27, 0)
		if w.overlay.view != nil || w.input.focus != (target{id: v.id, command: 7}) {
			t.Fatal("Esc over closed or lost focus")
		}
		before := len(v.got)
		win32.Send(w.hwnd, wmKeyDown, 13, 0)
		if len(v.got) != before+1 || v.got[len(v.got)-1] != 7 {
			t.Fatal("restored anchor focus cannot activate")
		}
		if !w.OpenOverlay(v.id, ov) || w.Snapshot() == nil {
			t.Fatal("overlay third open")
		}
		v.hide = true
		w.Invalidate()
		w.Snapshot()
		if w.overlay.view != nil || w.input.focus != (target{}) {
			t.Fatal("lost anchor left stale overlay focus")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type timedNoticePage struct {
	*editPage
	show  bool
	until time.Time
}

func (p *timedNoticePage) Draw(f *Frame) {
	p.editPage.Draw(f)
	if !p.show || !f.CanNotify() {
		return
	}
	if time.Now().Before(p.until) {
		f.Notice(p.box)
		f.WakeAt(p.until)
		return
	}
	p.show = false
}

func TestFocusedEditNoticeTimeoutAndClipRestore(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		p := &timedNoticePage{editPage: v, until: time.Now().Add(time.Second), show: true}
		w.view = p
		v.e.RequestFocus()
		s := v.redraw(t, w)
		if win32.Focus() != h || s.hole != v.box {
			t.Fatalf("focused notice missing: focus=%x hole=%+v", win32.Focus(), s.hole)
		}
		if w.wake != p.until {
			t.Fatalf("notice wake=%v want=%v", w.wake, p.until)
		}
		p.until = time.Now().Add(-time.Second)
		win32.Send(w.hwnd, 0x113, win32.WakeID, 0)
		win32.Update(w.hwnd)
		if !w.wake.IsZero() || p.show || s.hole != (gfx.Rect{}) || win32.Focus() != h || w.children[v.id].hwnd != h {
			t.Fatalf("timeout restore: show=%v hole=%+v focus=%x", p.show, s.hole, win32.Focus())
		}
	})
}

func TestDualWindowInputIsolation30Rounds(t *testing.T) {
	err := Run(func(a *App) error {
		p1 := &editPage{e: Edit{Value: "窗口甲-未提交"}}
		p2 := &editPage{e: Edit{Value: "窗口乙-未提交"}}
		w1, err := a.Open(Options{Width: 360, Height: 250}, p1)
		if err != nil {
			return err
		}
		defer w1.Close()
		w2, err := a.Open(Options{Width: 420, Height: 280}, p2)
		if err != nil {
			return err
		}
		defer w2.Close()
		w1.changeDPI(96)
		w2.changeDPI(144)
		w1.Invalidate()
		w2.Invalidate()
		w1.Snapshot()
		w2.Snapshot()

		round := func(i int) {
			t.Helper()
			for n, w := range []*Window{w1, w2} {
				pg := []*editPage{p1, p2}[n]
				pg.skip = true
				w.Invalidate()
				if w.Snapshot() == nil || len(w.children) != 0 {
					t.Fatalf("round %d window %d did not unmount", i, n)
				}
				pg.skip = false
				w.Invalidate()
				w.Snapshot()
				child := w.children[pg.id]
				if len(w.children) != 1 || child == nil || win32.ControlText(child.hwnd) != pg.e.Value {
					t.Fatalf("round %d window %d failed to restore %q", i, n, pg.e.Value)
				}
				if n == 0 && i%3 == 0 {
					anchor := w.input.regions[len(w.input.regions)-1].who
					if !w.OpenOverlay(anchor.id, &testOverlay{}) || w.Snapshot() == nil {
						t.Fatalf("round %d open overlay", i)
					}
					win32.Send(w.hwnd, wmKeyDown, 27, 0)
					w.Snapshot()
					if w.overlay.view != nil {
						t.Fatalf("round %d overlay did not close", i)
					}
				}
				if n == 1 && i%4 == 1 {
					d, e := w.OpenModal(Options{Width: 240, Height: 150}, &editPage{e: Edit{Value: "模态"}})
					if e != nil {
						t.Fatalf("round %d modal: %v", i, e)
					}
					if d.Snapshot() == nil {
						t.Fatalf("round %d modal frame", i)
					}
					win32.Send(d.hwnd, wmRequestClose, d.token, 0)
					w.Snapshot()
				}
			}
			scratch, e := a.Open(Options{Width: 260, Height: 160}, &editPage{e: Edit{Value: "临时"}})
			if e != nil {
				t.Fatalf("round %d scratch: %v", i, e)
			}
			scratch.Snapshot()
			win32.Destroy(scratch.hwnd)
		}
		for i := 0; i < 3; i++ {
			round(i)
		}
		// Let native text services finish their asynchronous initialization
		// before measurement. Never wait or relax the per-round limits after it.
		baseG, baseU, err := uitest.StableHandleBaseline(func() (int, int) {
			g, u := childHandles()
			return int(g), int(u)
		})
		if err != nil {
			return err
		}
		g0, u0 := uintptr(baseG), uintptr(baseU)
		for i := 3; i < 33; i++ {
			round(i)
			g, u := childHandles()
			if g == 0 || u == 0 || g > g0 || u > u0 {
				t.Fatalf("round %d handles GDI %d->%d USER %d->%d (baseline %d/%d)", i, g0, g, u0, u, g0, u0)
			}
			if p1.e.Value != "窗口甲-未提交" || p2.e.Value != "窗口乙-未提交" {
				t.Fatalf("round %d text crossed: %q %q", i, p1.e.Value, p2.e.Value)
			}
		}
		assertHandles(t, g0, u0)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
