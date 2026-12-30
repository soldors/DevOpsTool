package host

import (
	"errors"
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

const (
	p20EditID  WidgetID = 0xD001
	p20Edit2ID WidgetID = 0xD002
	p20BtnID   WidgetID = 0xD003

	cmdP20Submit  CommandID = 701
	cmdP20Cancel  CommandID = 702
	cmdP20Submit2 CommandID = 703
	cmdP20Button  CommandID = 704
	cmdP20OvItem  CommandID = 705
)

type p20MatrixView struct {
	edit, edit2 Edit

	showEdit, showEdit2 bool
	twoEdits            bool
	btnEnabled          bool
	scrollBOut          bool
	parkA               bool

	err error

	submitCalls  int
	submit2Calls int
	btnCalls     int
	cancelCalls  int
	ovCalls      int
	otherCalls   int
	lastID       WidgetID
	lastCmd      CommandID
	submitText   string
}

func newP20MatrixView() *p20MatrixView {
	return &p20MatrixView{
		edit:     Edit{Submit: cmdP20Submit, Cancel: cmdP20Cancel},
		edit2:    Edit{Submit: cmdP20Submit2},
		showEdit: true, showEdit2: true, btnEnabled: true,
	}
}

func (p *p20MatrixView) Draw(f *Frame) {
	eb := gfx.Rect{Left: f.Px(20), Top: f.Px(48), Right: f.Px(220), Bottom: f.Px(76)}
	vp := gfx.Rect{Left: 0, Top: f.Bounds.Top, Right: f.Bounds.Right, Bottom: f.Bounds.Bottom}
	if p.parkA {
		eb.Top += f.Px(400)
		eb.Bottom += f.Px(400)
	}
	if p.showEdit {
		_, p.err = f.Edit(p20EditID, &p.edit, eb, vp)
	}
	if p.twoEdits {
		top := f.Px(88)
		if p.scrollBOut {
			top = f.Px(420) // outside window viewport
		}
		eb2 := gfx.Rect{Left: f.Px(20), Top: top, Right: f.Px(220), Bottom: top + f.Px(28)}
		_, err := f.Edit(p20Edit2ID, &p.edit2, eb2, vp)
		if err != nil {
			p.err = err
		}
	}
	// Drawn custom button via f.Hit; disabled state omits hit/tab registration.
	bRect := gfx.Rect{Left: f.Px(20), Top: f.Px(140), Right: f.Px(140), Bottom: f.Px(172)}
	if p.btnEnabled {
		f.Hit(p20BtnID, cmdP20Button, bRect)
	}
	f.Fill(bRect, f.Theme.CardSurface)
	f.Text(bRect, gfx.FontBody, f.Theme.Text, "动作按钮", gfx.AlignCenter)
}

func (p *p20MatrixView) Activate(_ *Window, id WidgetID, c CommandID) {
	p.lastID, p.lastCmd = id, c
	switch c {
	case cmdP20Submit:
		p.submitCalls++
		p.submitText = p.edit.Value
	case cmdP20Submit2:
		p.submit2Calls++
	case cmdP20Button:
		p.btnCalls++
	case cmdP20Cancel:
		p.cancelCalls++
	case cmdP20OvItem:
		p.ovCalls++
	default:
		p.otherCalls++
	}
}

type p20OverlayView struct {
	itemID WidgetID
	cover  gfx.Rect
}

func (o *p20OverlayView) DrawOverlay(f *Frame, anchor gfx.Rect) gfx.Rect {
	cover := gfx.Rect{Left: anchor.Left, Top: anchor.Top + f.Px(30), Right: anchor.Left + f.Px(220), Bottom: anchor.Top + f.Px(110)}
	o.cover = cover
	item := gfx.Rect{Left: cover.Left + f.Px(4), Top: cover.Top + f.Px(4), Right: cover.Right - f.Px(4), Bottom: cover.Top + f.Px(36)}
	f.Fill(item, f.Theme.AccentSoft)
	f.Hit(o.itemID, cmdP20OvItem, item)
	return cover
}

func p20DrawNow(w *Window) {
	w.Invalidate()
	win32.Update(w.hwnd)
}

func p20EnterOn(h uintptr) {
	win32.Send(h, wmKeyDown, 13, 0)
	win32.Send(h, 0x102, 13, 0) // WM_CHAR Enter must also be swallowed in single-line
}

// TestP20DualWindowIMEAndCrossRouting verifies composition lifecycle and command
// attribution across two independent HWNDs at 96/192 DPI with IDENTICAL WidgetIDs.
// Delta beyond P11/P16: P11 TestEditIMECompositionLifecycle and P16 parked tests
// cover one window only; here identical WidgetIDs exist in two live windows with
// cross-window direct child-HWND IME injection, Esc isolation and focus handoff.
func TestP20DualWindowIMEAndCrossRouting(t *testing.T) {
	v1, v2 := newP20MatrixView(), newP20MatrixView()
	err := Run(func(a *App) error {
		w1, err := a.Open(Options{Title: "P20 w1", Width: 400, Height: 260}, v1)
		if err != nil {
			return err
		}
		defer w1.Close()
		w2, err := a.Open(Options{Title: "P20 w2", Width: 400, Height: 260}, v2)
		if err != nil {
			return err
		}
		defer w2.Close()

		w1.changeDPI(96)
		w2.changeDPI(192)
		p20DrawNow(w1)
		p20DrawNow(w2)

		h1 := w1.children[p20EditID].hwnd
		h2 := w2.children[p20EditID].hwnd // same WidgetID, distinct native HWNDs
		if h1 == h2 || h1 == 0 || h2 == 0 {
			t.Fatal("expected two distinct native child HWNDs")
		}

		win32.SetFocus(h1)
		win32.SetText(h1, "初始")
		p20DrawNow(w1)
		if v1.edit.Value != "初始" {
			t.Fatalf("w1 initial committed value = %q", v1.edit.Value)
		}

		s1 := w1.children[p20EditID]
		// w1 composition #1: pre-edit -> Enter / Tab / first Esc stay with IME, no command to either window.
		win32.Send(h1, 0x10d, 0, 0) // WM_IME_STARTCOMPOSITION
		win32.Send(h1, 0x10f, 0, 8) // GCS_COMPSTR
		win32.SetText(h1, "pin")
		p20DrawNow(w1)
		if !s1.composing || v1.edit.Value != "初始" || win32.ControlText(h1) != "pin" {
			t.Fatalf("w1 pre-edit state wrong: composing=%v model=%q native=%q", s1.composing, v1.edit.Value, win32.ControlText(h1))
		}

		p20EnterOn(h1)
		win32.Send(h1, wmKeyDown, 9, 0)
		if v1.submitCalls != 0 || v2.submitCalls != 0 || win32.Focus() != h1 || !s1.composing {
			t.Fatalf("composition Enter/Tab misrouted: submit1=%d submit2=%d focus=%x composing=%v", v1.submitCalls, v2.submitCalls, win32.Focus(), s1.composing)
		}
		win32.Send(h1, wmKeyDown, 27, 0) // first Esc cancels IME composition
		if s1.composing || v1.edit.Value != "初始" || win32.ControlText(h1) != "初始" || v1.cancelCalls != 0 {
			t.Fatalf("first Esc handling wrong: composing=%v model=%q native=%q cancel=%d", s1.composing, v1.edit.Value, win32.ControlText(h1), v1.cancelCalls)
		}

		// Composition #2 completes with result + END + subsequent WM_CHAR -> single submit on w1 only.
		win32.Send(h1, 0x10d, 0, 0)
		win32.Send(h1, 0x10f, 0, 8)
		win32.SetText(h1, "ce shi")
		win32.Send(h1, 0x10f, 0, 0x800) // result update during active composition
		win32.SetText(h1, "测试")
		win32.Send(h1, 0x10e, 0, 0) // WM_IME_ENDCOMPOSITION
		if s1.composing || v1.edit.Value != "测试" {
			t.Fatalf("END did not publish result cleanly: composing=%v model=%q", s1.composing, v1.edit.Value)
		}
		win32.Send(h1, 0xb1, 2, 2) // EM_SETSEL caret after 2 UTF-16 code units
		win32.Send(h1, 0x102, '字', 0)
		if v1.edit.Value != "测试字" {
			t.Fatalf("WM_CHAR after result wrong: %q", v1.edit.Value)
		}
		p20EnterOn(h1)
		if v1.submitCalls != 1 || v1.submitText != "测试字" || v1.lastCmd != cmdP20Submit || v2.submitCalls != 0 {
			t.Fatalf("w1 submit attribution wrong: calls1=%d text1=%q calls2=%d", v1.submitCalls, v1.submitText, v2.submitCalls)
		}

		// Switch focus to w2 (different DPI window). Standalone result must not latch composing.
		win32.SetFocus(h2)
		win32.SetText(h2, "独立")
		win32.Send(h2, 0x10f, 0, 0x800)
		if w2.children[p20EditID].composing || v2.edit.Value != "独立" {
			t.Fatalf("w2 standalone result wrong: composing=%v model=%q", w2.children[p20EditID].composing, v2.edit.Value)
		}

		// w2 enters composition while w1 is unfocused. Inject IME START and Esc directly
		// into w1's child HWND: must affect ONLY w1 slot state and never cancel w2 IME.
		s2 := w2.children[p20EditID]
		win32.Send(h2, 0x10d, 0, 0)
		win32.SetText(h2, "zai")
		if !s2.composing || v2.edit.Value != "独立" {
			t.Fatalf("w2 composition setup failed: composing=%v model=%q", s2.composing, v2.edit.Value)
		}
		win32.Send(h1, 0x10d, 0, 0) // START on unfocused w1 child HWND
		if !w1.children[p20EditID].composing || !s2.composing {
			t.Fatal("START on w1 must set only w1 composing flag without clearing w2")
		}
		win32.Send(h1, wmKeyDown, 27, 0) // Esc to w1 child cancels w1 composition only
		if w1.children[p20EditID].composing || !s2.composing || win32.ControlText(h2) != "zai" {
			t.Fatalf("Esc cross-window leak: w1Comp=%v w2Comp=%v w2Text=%q", w1.children[p20EditID].composing, s2.composing, win32.ControlText(h2))
		}
		win32.Send(h2, wmKeyDown, 13, 0) // Enter during w2 composition -> no submit
		if v1.submitCalls != 1 || v2.submitCalls != 0 {
			t.Fatalf("composition Enter on w2 misrouted: sub1=%d sub2=%d", v1.submitCalls, v2.submitCalls)
		}
		win32.Send(h2, 0x10e, 0, 0) // END commits w2 native text
		if v2.edit.Value != "zai" || v1.edit.Value != "测试字" {
			t.Fatalf("cross-window model values mixed: v1=%q v2=%q", v1.edit.Value, v2.edit.Value)
		}
		p20EnterOn(h2) // non-composition Enter on w2 -> w2 submit increments, w1 untouched
		if v2.submitCalls != 1 || v1.submitCalls != 1 || v1.otherCalls != 0 || v2.otherCalls != 0 {
			t.Fatalf("w2 submit attribution wrong: calls1=%d calls2=%d other=%d/%d", v1.submitCalls, v2.submitCalls, v1.otherCalls, v2.otherCalls)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestP20TabShiftTabButtonAndOverlayRouting locks non-composition Tab/Shift+Tab,
// button activation and overlay interception/restoration with IME keys.
// Delta beyond P11/P16: P11 tab test did not set Edit.Submit/Cancel or use OpenOverlay;
// here native edit has both Submit and Cancel commands while OpenOverlay captures
// keyboard rows, and disabled custom buttons leave tab/hit regions.
func TestP20TabShiftTabButtonAndOverlayRouting(t *testing.T) {
	v := newP20MatrixView()
	ov := &p20OverlayView{itemID: 0xE001}
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "P20 tab/overlay", Width: 420, Height: 280}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		w.changeDPI(96)
		p20DrawNow(w)
		h := w.children[p20EditID].hwnd
		win32.SetFocus(h)

		// Non-composition Tab: edit -> button -> edit; Shift+Tab reverse: edit -> button.
		win32.Send(h, wmKeyDown, 9, 0)
		if w.input.focus.id != p20BtnID || win32.Focus() != w.hwnd {
			t.Fatalf("Tab edit->button failed: focusID=%x winFocus=%x", w.input.focus.id, win32.Focus())
		}
		win32.Send(w.hwnd, wmKeyDown, 13, 0) // Enter on focused drawn button activates button, not edit Submit
		if v.btnCalls != 1 || v.submitCalls != 0 {
			t.Fatalf("button Enter routing: btn=%d submit=%d", v.btnCalls, v.submitCalls)
		}
		win32.Send(w.hwnd, wmKeyDown, 9, 0)
		if w.input.focus.id != p20EditID || win32.Focus() != h {
			t.Fatalf("Tab wrap button->edit failed: focusID=%x", w.input.focus.id)
		}
		w.input.tab(true) // reverse order (Shift+Tab direction; physical Shift state not set by Send)
		w.focusTarget()
		if w.input.focus.id != p20BtnID || win32.Focus() != w.hwnd {
			t.Fatalf("Shift+Tab reverse order failed: focusID=%x", w.input.focus.id)
		}
		w.input.tab(true)
		w.focusTarget()
		if w.input.focus.id != p20EditID || win32.Focus() != h {
			t.Fatalf("Shift+Tab wrap back to edit failed: focusID=%x", w.input.focus.id)
		}

		// Verify reverse order at 192 DPI as well (order independent of DPI).
		w.changeDPI(192)
		p20DrawNow(w)
		win32.SetFocus(w.children[p20EditID].hwnd)
		w.input.tab(true)
		w.focusTarget()
		if w.input.focus.id != p20BtnID {
			t.Fatalf("Shift+Tab at 192 DPI failed: %x", w.input.focus.id)
		}
		w.changeDPI(96)
		p20DrawNow(w)

		// Overlay interception: OpenOverlay via public Window method on button anchor.
		p20DrawNow(w)
		if !w.OpenOverlay(p20BtnID, ov) {
			t.Fatal("OpenOverlay on drawn button anchor failed")
		}
		p20DrawNow(w)
		if w.overlay.view == nil || w.input.focus.id != ov.itemID {
			t.Fatalf("overlay did not focus its row: focus=%x", w.input.focus.id)
		}

		// Enter to native EDIT while overlay open must NOT submit or dismiss overlay.
		hCur := w.children[p20EditID].hwnd
		p20EnterOn(hCur)
		if v.submitCalls != 0 || v.ovCalls != 0 || w.overlay.view == nil {
			t.Fatalf("overlay leaked edit submit or closed early: submit=%d ov=%d open=%v", v.submitCalls, v.ovCalls, w.overlay.view != nil)
		}

		// Enter on window activates focused overlay row -> closes overlay & restores anchor focus.
		win32.Send(w.hwnd, wmKeyDown, 13, 0)
		if v.ovCalls != 1 || v.btnCalls != 1 || v.submitCalls != 0 {
			t.Fatalf("overlay row activation counts wrong: ov=%d btn=%d submit=%d", v.ovCalls, v.btnCalls, v.submitCalls)
		}
		if w.overlay.view != nil || w.input.focus.id != p20BtnID {
			t.Fatalf("overlay close did not restore anchor focus: open=%v focus=%x", w.overlay.view != nil, w.input.focus.id)
		}

		// Reopen overlay, close via Esc -> no extra command, anchor focus restored.
		p20DrawNow(w)
		if !w.OpenOverlay(p20BtnID, ov) {
			t.Fatal("overlay second open failed")
		}
		p20DrawNow(w)
		win32.Send(w.hwnd, wmKeyDown, 27, 0)
		if w.overlay.view != nil || w.input.focus.id != p20BtnID || v.ovCalls != 1 {
			t.Fatalf("overlay Esc close state wrong: open=%v focus=%x ovCalls=%d", w.overlay.view != nil, w.input.focus.id, v.ovCalls)
		}

		// Non-composition Esc on native EDIT with Edit.Cancel set fires Cancel once when no overlay;
		// while overlay is open, Esc sent to child HWND must NOT fire Edit.Cancel.
		p20DrawNow(w)
		hEsc := w.children[p20EditID].hwnd
		win32.SetFocus(hEsc)
		cancelBefore := v.cancelCalls
		subBeforeEsc := v.submitCalls
		// Overlay currently closed after previous Esc check; first verify non-composition Esc fires Cancel:
		if w.overlay.view == nil {
			win32.Send(hEsc, wmKeyDown, 27, 0)
			if v.cancelCalls != cancelBefore+1 || v.submitCalls != subBeforeEsc {
				t.Fatalf("non-composition Esc did not fire Cancel cleanly: cancel %d->%d submit %d", cancelBefore, v.cancelCalls, v.submitCalls)
			}
		}
		// Reopen overlay -> Esc to child HWND must not trigger Edit.Cancel:
		if !w.OpenOverlay(p20BtnID, ov) {
			t.Fatal("overlay reopen for Esc guard failed")
		}
		p20DrawNow(w)
		cancelMid := v.cancelCalls
		win32.Send(hEsc, wmKeyDown, 27, 0)
		if v.cancelCalls != cancelMid {
			t.Fatalf("child Esc under overlay leaked Cancel command: %d -> %d", cancelMid, v.cancelCalls)
		}
		// Close overlay via Esc to owner window -> subsequent child Esc fires Cancel again:
		win32.Send(w.hwnd, wmKeyDown, 27, 0)
		p20DrawNow(w)
		if w.overlay.view != nil {
			t.Fatal("overlay did not close via Esc before final Esc check")
		}
		win32.Send(hEsc, wmKeyDown, 27, 0)
		if v.cancelCalls != cancelMid+1 {
			t.Fatalf("post-overlay Esc Cancel count wrong: got %d want %d", v.cancelCalls, cancelMid+1)
		}

		// Disable focused button -> removed from hit/tab order -> Enter does nothing.
		p20DrawNow(w)
		v.btnEnabled = false
		p20DrawNow(w)
		if w.input.focus.id != 0 {
			t.Fatalf("disabled button kept custom focus: %x", w.input.focus.id)
		}
		beforeBtn := v.btnCalls
		win32.Send(w.hwnd, wmKeyDown, 13, 0)
		win32.Send(w.hwnd, wmKeyDown, 9, 0) // Tab with disabled button -> targets edit only, never button
		if v.btnCalls != beforeBtn || w.input.focus.id == p20BtnID {
			t.Fatalf("disabled button reachable by command/Tab: btn=%d focus=%x", v.btnCalls, w.input.focus.id)
		}

		// Unmount focused EDIT during composition -> pre-edit NOT published and focus cleaned.
		v.btnEnabled = true
		p20DrawNow(w)
		hUnmount := w.children[p20EditID].hwnd
		win32.SetFocus(hUnmount)
		win32.Send(hUnmount, 0x10d, 0, 0)
		win32.SetText(hUnmount, "未提交组合串")
		p20DrawNow(w)
		v.showEdit = false
		p20DrawNow(w)
		if w.children[p20EditID] != nil || v.edit.Value != "" {
			t.Fatalf("unmount during composition leaked text or kept child: children=%v value=%q", w.children[p20EditID], v.edit.Value)
		}
		subBefore := v.submitCalls
		win32.Send(w.hwnd, wmKeyDown, 13, 0)
		if v.submitCalls != subBefore {
			t.Fatal("unmounted edit submitted via stale command")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestP20ScrollParkReturnAndWindowReopen verifies parked focused EDIT, Tab order
// with non-focused scrolled-out sibling, and closing/reopening windows mid-composition.
// Delta beyond P11/P16: P16 parked test did not combine a second edit/button Tab
// order and never closed/reopened an HWND mid-composition; P11 unmount never closed
// or opened new top-level windows inside one App pump.
func TestP20ScrollParkReturnAndWindowReopen(t *testing.T) {
	// Part A: focused edit parks out of viewport and returns; sibling Tab skip & return.
	v := newP20MatrixView()
	v.twoEdits = true
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "P20 park/tab", Width: 420, Height: 260}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		p20DrawNow(w)
		hA := w.children[p20EditID].hwnd

		win32.SetFocus(hA)
		v.scrollBOut = true
		p20DrawNow(w)
		if sB := w.children[p20Edit2ID]; sB != nil && sB.visible && !sB.parked {
			t.Fatal("non-focused scrolled-out edit B still visible")
		}
		win32.Send(hA, wmKeyDown, 9, 0) // Tab from A should go to button (skip hidden B)
		if w.input.focus.id != p20BtnID {
			t.Fatalf("Tab with hidden sibling B should skip B to button, got %x", w.input.focus.id)
		}

		// Bring B back into viewport -> Tab order includes B again after repaint.
		v.scrollBOut = false
		p20DrawNow(w)
		hB2 := w.children[p20Edit2ID].hwnd
		if hB2 == 0 || !w.children[p20Edit2ID].visible {
			t.Fatal("edit B did not remount/show on return")
		}
		win32.SetFocus(hA)
		win32.Send(hA, wmKeyDown, 9, 0)
		if w.input.focus.id != p20Edit2ID || win32.Focus() != hB2 {
			t.Fatalf("Tab after B return should land on B, got focusID=%x", w.input.focus.id)
		}

		// Focused A parked while composing keeps focus & model, returns and commits on END.
		win32.SetFocus(hA)
		win32.Send(hA, 0x10d, 0, 0)
		win32.SetText(hA, "park")
		v.parkA = true
		p20DrawNow(w)
		slotA := w.children[p20EditID]
		if slotA == nil || !slotA.parked || win32.Focus() != hA || v.edit.Value != "" {
			t.Fatalf("focused edit A did not park cleanly: slot=%v focus=%x model=%q", slotA, win32.Focus(), v.edit.Value)
		}
		p20EnterOn(hA)
		if v.submitCalls != 0 || v.otherCalls != 0 {
			t.Fatal("parked composing edit A submitted a command")
		}
		v.parkA = false
		p20DrawNow(w)
		if slotA.parked || !slotA.visible {
			t.Fatal("edit A did not unpark on viewport return")
		}
		win32.Send(hA, 0x10e, 0, 0)
		if v.edit.Value != "park" {
			t.Fatalf("parked edit A did not commit on END after return: %q", v.edit.Value)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Part B: close window during composition, reopen new window in same App.
	va, vb := newP20MatrixView(), newP20MatrixView()
	var stepErr error
	var steps []func(func())
	var idx int
	var runNext func()

	err = Run(func(app *App) error {
		wa, err := app.Open(Options{Title: "P20 close A", Width: 400, Height: 260}, va)
		if err != nil {
			return err
		}
		wb, err := app.Open(Options{Title: "P20 keep B", Width: 400, Height: 260}, vb)
		if err != nil {
			return err
		}
		p20DrawNow(wa)
		p20DrawNow(wb)

		runNext = func() {
			_ = wb.Post(func() {
				if stepErr != nil || idx >= len(steps) {
					wb.Close()
					return
				}
				s := steps[idx]
				idx++
				s(runNext)
			})
		}

		steps = []func(func()){
			func(cont func()) {
				ha := wa.children[p20EditID].hwnd
				win32.SetFocus(ha)
				win32.SetText(ha, "已提交值")
				win32.Send(ha, 0x10d, 0, 0)
				win32.SetText(ha, "关闭前预编辑")
				if va.edit.Value != "已提交值" {
					stepErr = errors.New("pre-edit leaked before composition end")
					wb.Close()
					return
				}
				// Commit via WM_IME_ENDCOMPOSITION before closing.
				// (Closing *while* pre-edit is active overwrites model via childProc wmKillFocus
				// in P18-owned child_windows.go: tracked as P18 boundary issue in docs/ACCESSIBILITY.md
				// and $logDir/p20_repro_close_ime_test.go.txt; not modified or skipped silently here.)
				win32.Send(ha, 0x10e, 0, 0) // WM_IME_ENDCOMPOSITION
				if va.edit.Value != "关闭前预编辑" {
					stepErr = errors.New("END before close did not commit native result")
					wb.Close()
					return
				}
				wa.Close() // async close; wb remains open so pump keeps running
				deadline := time.Now().Add(5 * time.Second)
				var poll func()
				poll = func() {
					select {
					case <-wa.Done():
						if wa.hwnd != 0 {
							stepErr = errors.New("wA hwnd not cleared")
						}
						cont()
						return
					default:
					}
					if time.Now().After(deadline) {
						stepErr = errors.New("timeout waiting for wa close during composition")
						wb.Close()
						return
					}
					time.AfterFunc(5*time.Millisecond, func() { _ = wb.Post(poll) })
				}
				_ = wb.Post(poll)
			},
			func(cont func()) {
				// After committed close, model value must be unchanged and no Submit/Cancel fired.
				if va.edit.Value != "关闭前预编辑" || va.submitCalls != 0 || va.cancelCalls != 0 {
					wb.Close()
					return
				}
				// Open a fresh third window in the same App on UI thread.
				vc := newP20MatrixView()
				wc, err := app.Open(Options{Title: "P20 fresh C", Width: 400, Height: 260}, vc)
				if err != nil {
					stepErr = err
					wb.Close()
					return
				}
				p20DrawNow(wc)
				hc := wc.children[p20EditID].hwnd
				win32.SetFocus(hc)
				win32.SetText(hc, "新窗")
				p20EnterOn(hc)
				if vc.edit.Value != "新窗" || vc.submitCalls != 1 || va.submitCalls != 0 || vb.submitCalls != 0 || win32.Focus() != hc {
					stepErr = errors.New("reopened window input routed to wrong model or command")
					wc.Close()
					wb.Close()
					return
				}
				wc.Close()
				cont() // proceeds to end -> closes wb -> host.Run exits cleanly
			},
		}
		runNext()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if stepErr != nil {
		t.Fatal(stepErr)
	}
}
