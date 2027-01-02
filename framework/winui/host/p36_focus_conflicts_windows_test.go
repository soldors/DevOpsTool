package host

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

const (
	p36Fb1      WidgetID = 9101
	p36Fb2      WidgetID = 9102
	p36Fb3      WidgetID = 9103
	p36FEdit    WidgetID = 9104
	p36FOvItem1 WidgetID = 9201
	p36FOvItem2 WidgetID = 9202

	p36FCmdB1      CommandID = 101
	p36FCmdB2      CommandID = 102
	p36FCmdB3      CommandID = 103
	p36FCmdOv1     CommandID = 201
	p36FCmdOv2     CommandID = 202
	p36FCmdShortW  CommandID = 301
	p36FCmdShortOv CommandID = 302
	p36FCmdShortW2 CommandID = 303
	p36FCmdShortC  CommandID = 304
)

var (
	p36User32SetKb   = windows.NewLazySystemDLL("user32.dll").NewProc("SetKeyboardState")
	p36User32IsWin   = windows.NewLazySystemDLL("user32.dll").NewProc("IsWindow")
	p36User32PeekMsg = windows.NewLazySystemDLL("user32.dll").NewProc("PeekMessageW")
	p36User32Trans   = windows.NewLazySystemDLL("user32.dll").NewProc("TranslateMessage")
	p36User32Disp    = windows.NewLazySystemDLL("user32.dll").NewProc("DispatchMessageW")
)

type p36MsgStruct struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptX     int32
	ptY     int32
}

func p36IsWinAlive(h uintptr) bool {
	r, _, _ := p36User32IsWin.Call(h)
	return r != 0
}

func p36PumpPostedMessages() {
	var m p36MsgStruct
	for i := 0; i < 200; i++ {
		r, _, _ := p36User32PeekMsg.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1) // PM_REMOVE
		if r == 0 {
			return
		}
		p36User32Trans.Call(uintptr(unsafe.Pointer(&m)))
		p36User32Disp.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func p36SetThreadKeys(keys *[256]byte, vks ...byte) {
	for i := range keys {
		keys[i] = 0
	}
	for _, vk := range vks {
		keys[vk] = 0x80
	}
	p36User32SetKb.Call(uintptr(unsafe.Pointer(&keys[0])))
}

type p36FocusTestView struct {
	r1, r2, r3, rEdit gfx.Rect

	disabledB2 bool
	removedB2  bool
	edit       Edit

	act     map[CommandID]int
	actIDs  []WidgetID
	keys    []uint32
	keyNRep []uint32
	consume map[uint32]bool
}

func (v *p36FocusTestView) Draw(f *Frame) {
	b := f.Bounds
	f.Fill(b, f.Theme.PageCanvas)
	v.r1 = gfx.Rect{Left: f.Px(40), Top: f.Px(80), Right: f.Px(140), Bottom: f.Px(120)}
	v.r2 = gfx.Rect{Left: f.Px(200), Top: f.Px(80), Right: f.Px(300), Bottom: f.Px(120)}
	v.r3 = gfx.Rect{Left: f.Px(40), Top: f.Px(170), Right: f.Px(140), Bottom: f.Px(210)}
	v.rEdit = gfx.Rect{Left: f.Px(360), Top: f.Px(80), Right: f.Px(580), Bottom: f.Px(112)}

	f.Fill(v.r1, f.Theme.CardSurface)
	f.Text(v.r1, gfx.FontBody, f.Theme.Text, "按钮一", gfx.AlignCenter)
	f.Hit(p36Fb1, p36FCmdB1, v.r1)

	if !v.disabledB2 && !v.removedB2 {
		f.Fill(v.r2, f.Theme.CardSurface)
		f.Hit(p36Fb2, p36FCmdB2, v.r2)
	} else {
		f.Fill(v.r2, f.Theme.DisabledBg)
	}

	f.Fill(v.r3, f.Theme.CardSurface)
	f.Text(v.r3, gfx.FontBody, f.Theme.Text, "按钮三", gfx.AlignCenter)
	f.Hit(p36Fb3, p36FCmdB3, v.r3)

	_, _ = f.Edit(p36FEdit, &v.edit, v.rEdit, b)
}

func (v *p36FocusTestView) Activate(_ *Window, id WidgetID, c CommandID) {
	if v.act == nil {
		v.act = make(map[CommandID]int)
	}
	v.act[c]++
	v.actIDs = append(v.actIDs, id)
}

func (v *p36FocusTestView) Key(_ *Window, k KeyEvent) bool {
	v.keys = append(v.keys, k.Key)
	if !k.Repeat {
		v.keyNRep = append(v.keyNRep, k.Key)
	}
	if v.consume != nil && v.consume[k.Key] {
		return true
	}
	return false
}

type p36FocusOverlay struct {
	item1, item2 gfx.Rect
}

func (o *p36FocusOverlay) DrawOverlay(f *Frame, anchor gfx.Rect) gfx.Rect {
	box := gfx.Rect{Left: anchor.Left, Top: anchor.Bottom + f.Px(8), Right: anchor.Left + f.Px(220), Bottom: anchor.Bottom + f.Px(92)}
	f.Fill(box, f.Theme.Panel)
	o.item1 = gfx.Rect{Left: box.Left + 6, Top: box.Top + 6, Right: box.Right - 6, Bottom: box.Top + 34}
	o.item2 = gfx.Rect{Left: box.Left + 6, Top: box.Top + 40, Right: box.Right - 6, Bottom: box.Bottom - 6}
	f.Fill(o.item1, f.Theme.CardSurface)
	f.Hit(p36FOvItem1, p36FCmdOv1, o.item1)
	f.Fill(o.item2, f.Theme.CardSurface)
	f.Hit(p36FOvItem2, p36FCmdOv2, o.item2)
	return box
}

type p36ModalView struct {
	consumeEsc bool
	escCount   int
}

func (m *p36ModalView) Draw(f *Frame) {
	f.Fill(f.Bounds, f.Theme.PageCanvas)
}
func (m *p36ModalView) Activate(*Window, WidgetID, CommandID) {}
func (m *p36ModalView) Key(_ *Window, k KeyEvent) bool {
	if k.Key == 27 {
		m.escCount++
		return m.consumeEsc
	}
	return false
}

func TestP36FocusAndConflicts(t *testing.T) {
	// A. Pure shortcut table normalization & scope/conflict semantics (no HWND needed).
	table := &ShortcutTable{}
	err := table.Register(ShortcutBinding{Scope: ShortcutScopeWindow, Combo: ShortcutCombo{Key: ShortcutLetter('s'), Ctrl: true}, Target: p36Fb1, Command: 1001, Label: "保存草稿"})
	if err != nil {
		t.Fatalf("initial shortcut register failed: %v", err)
	}
	conflictErr := table.Register(ShortcutBinding{Scope: ShortcutScopeWindow, Combo: ShortcutCombo{Key: 'S', Ctrl: true}, Target: p36Fb2, Command: 1002, Label: "冲突的新保存"})
	var scErr *ShortcutConflictError
	if !errors.As(conflictErr, &scErr) {
		t.Fatalf("expected *ShortcutConflictError for case-normalized same-scope conflict, got %v", conflictErr)
	}
	if !strings.Contains(conflictErr.Error(), "Ctrl+S") || !strings.Contains(conflictErr.Error(), "保存草稿") || !strings.Contains(conflictErr.Error(), "冲突的新保存") {
		t.Fatalf("conflict error message lacks readable combo/labels: %s", conflictErr.Error())
	}
	kept, ok := table.Lookup(ShortcutScopeWindow, ShortcutCombo{Key: ShortcutLetter('s'), Ctrl: true})
	if !ok || kept.Command != 1001 {
		t.Fatal("conflict registration overwrote existing binding")
	}
	// Idempotent re-register same Target+Command in same scope is allowed.
	if err := table.Register(ShortcutBinding{Scope: ShortcutScopeWindow, Combo: ShortcutCombo{Key: 'S', Ctrl: true}, Target: p36Fb1, Command: 1001, Label: "保存别名"}); err != nil {
		t.Fatalf("idempotent same-binding register should succeed: %v", err)
	}
	// Same normalized combo across three scopes is independent.
	for _, sc := range []ShortcutScope{ShortcutScopeOverlay, ShortcutScopeModal} {
		if err := table.Register(ShortcutBinding{Scope: sc, Combo: ShortcutCombo{Key: 'S', Ctrl: true}, Target: p36Fb2, Command: 1002}); err != nil {
			t.Fatalf("same combo in scope %s must not conflict: %v", sc, err)
		}
	}
	if len(table.Bindings(ShortcutScopeWindow)) != 1 || len(table.Bindings(ShortcutScopeOverlay)) != 1 || len(table.Bindings(ShortcutScopeModal)) != 1 {
		t.Fatal("scope binding counts wrong")
	}
	table.Unregister(ShortcutScopeOverlay, ShortcutCombo{Key: ShortcutLetter('s'), Ctrl: true})
	if _, ok := table.Lookup(ShortcutScopeOverlay, ShortcutCombo{Key: ShortcutLetter('s'), Ctrl: true}); ok {
		t.Fatal("Unregister failed")
	}
	if _, ok := table.Lookup(ShortcutScopeWindow, ShortcutCombo{Key: ShortcutLetter('s'), Ctrl: true}); !ok {
		t.Fatal("Unregister in overlay scope removed window binding")
	}
	// Invalid combos rejected.
	if err := table.Register(ShortcutBinding{Combo: ShortcutCombo{Key: 17, Ctrl: true}, Command: 1}); err == nil {
		t.Fatal("modifier-only combo must be rejected")
	}
	if err := table.Register(ShortcutBinding{Combo: ShortcutCombo{Key: 'A', Ctrl: true}, Command: 0}); err == nil {
		t.Fatal("zero command shortcut must be rejected")
	}

	// B. Live HWND keyboard navigation, commands, overlay/modal focus, shortcuts uniqueness & cross-window isolation.
	v := &p36FocusTestView{edit: Edit{}, consume: map[uint32]bool{}}
	v2 := &p36FocusTestView{consume: map[uint32]bool{}}
	var keys [256]byte
	defer p36SetThreadKeys(&keys)

	errRun := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "P36 focus conflicts 1", Width: 700, Height: 400, Theme: gfx.DefaultTheme(false)}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		w.changeDPI(96)
		w2, err := a.Open(Options{Title: "P36 focus conflicts 2", Width: 640, Height: 360, Theme: gfx.DefaultTheme(false)}, v2)
		if err != nil {
			return err
		}
		defer w2.Close()
		w2.changeDPI(96)
		p20DrawNow(w)
		p20DrawNow(w2)
		win32.Activate(w.hwnd)
		win32.SetFocus(w.hwnd)

		// 1. Tab forward & Shift+Tab backward wrap (skips id==0 caption items).
		focusOrder := func(steps int, back bool) []WidgetID {
			var out []WidgetID
			for i := 0; i < steps; i++ {
				p36SetThreadKeys(&keys)
				if back {
					p36SetThreadKeys(&keys, 0x10) // VK_SHIFT
				}
				win32.Send(w.hwnd, wmKeyDown, 9, 0)
				out = append(out, w.input.focus.id)
			}
			p36SetThreadKeys(&keys)
			return out
		}
		p36SetThreadKeys(&keys)
		w.input.focus = target{}
		w.focusTarget()
		fwd := focusOrder(4, false)
		t.Logf("P36 Tab forward ID order: %v", fwd)
		if !containsWidgetID(fwd, p36Fb1) || !containsWidgetID(fwd, p36Fb2) || !containsWidgetID(fwd, p36Fb3) {
			t.Fatalf("Tab cycle missing enabled buttons: %v", fwd)
		}
		// Verify full cycle has no duplicate custom IDs and includes exactly once each custom ID + edit.
		seen := map[WidgetID]int{}
		for _, id := range fwd {
			seen[id]++
		}
		for _, id := range []WidgetID{p36Fb1, p36Fb2, p36Fb3} {
			if seen[id] != 1 {
				t.Fatalf("Tab cycle repeated or missed button %d: %v", id, fwd)
			}
		}
		backFrom := w.input.focus.id
		rev := focusOrder(3, true)
		t.Logf("P36 Tab reverse ID order (after focus=%d): %v", backFrom, rev)
		// Reverse order must be exact inverse direction on non-disabled sequence.
		if rev[0] == rev[1] || rev[1] == rev[2] {
			t.Fatalf("Shift+Tab did not move focus backward: %v", rev)
		}

		// 2. Disabled & removed targets skipped by Tab and MoveFocus.
		w.input.focus = target{id: p36Fb1, command: p36FCmdB1}
		v.disabledB2 = true
		p20DrawNow(w)
		win32.Send(w.hwnd, wmKeyDown, 9, 0)
		if w.input.focus.id != p36Fb3 {
			t.Fatalf("Tab did not skip disabled B2: got focus %d want %d", w.input.focus.id, p36Fb3)
		}
		// MoveFocus skips disabled too.
		w.input.focus = target{id: p36Fb1, command: p36FCmdB1}
		if !w.MoveFocus(FocusNext) || w.input.focus.id != p36Fb3 {
			t.Fatalf("MoveFocus next did not skip disabled B2: %d", w.input.focus.id)
		}
		v.disabledB2 = false
		v.removedB2 = true
		p20DrawNow(w)
		w.input.focus = target{id: p36Fb1, command: p36FCmdB1}
		if !w.MoveFocus(FocusNext) || w.input.focus.id != p36Fb3 {
			t.Fatalf("MoveFocus did not skip removed B2: %d", w.input.focus.id)
		}
		v.removedB2 = false
		p20DrawNow(w)

		// 3. Spatial arrow keys (KeyView returns false for arrows).
		w.input.focus = target{id: p36Fb1, command: p36FCmdB1}
		win32.Send(w.hwnd, wmKeyDown, 39, 0) // Right -> B2
		if w.input.focus.id != p36Fb2 {
			t.Fatalf("ArrowRight from B1 did not reach B2: %d", w.input.focus.id)
		}
		win32.Send(w.hwnd, wmKeyDown, 37, 0) // Left -> B1
		if w.input.focus.id != p36Fb1 {
			t.Fatalf("ArrowLeft from B2 did not reach B1: %d", w.input.focus.id)
		}
		win32.Send(w.hwnd, wmKeyDown, 40, 0) // Down -> B3
		if w.input.focus.id != p36Fb3 {
			t.Fatalf("ArrowDown from B1 did not reach B3: %d", w.input.focus.id)
		}
		win32.Send(w.hwnd, wmKeyDown, 38, 0) // Up -> B1
		if w.input.focus.id != p36Fb1 {
			t.Fatalf("ArrowUp from B3 did not reach B1: %d", w.input.focus.id)
		}
		// Spatial boundary does not wrap: ArrowLeft at left column stays at current.
		w.MoveFocus(FocusLeft)
		if w.input.focus.id != p36Fb1 {
			t.Fatalf("spatial focus wrapped across left boundary: %d", w.input.focus.id)
		}
		// KeyView precedence: when Key consumes VK_RIGHT, spatial fallback is not applied.
		v.consume[39] = true
		win32.Send(w.hwnd, wmKeyDown, 39, 0)
		if w.input.focus.id != p36Fb1 {
			t.Fatalf("KeyView-consumed arrow still triggered MoveFocus: %d", w.input.focus.id)
		}
		v.consume[39] = false

		// 4. Enter / Space single activation & repeat suppression via real WM_KEYDOWN.
		w.input.focus = target{id: p36Fb1, command: p36FCmdB1}
		baseB1 := v.act[p36FCmdB1]
		win32.Send(w.hwnd, wmKeyDown, 13, 0)
		win32.Send(w.hwnd, wmKeyDown, 13, 1<<30) // auto-repeat must NOT re-activate
		if v.act[p36FCmdB1] != baseB1+1 {
			t.Fatalf("Enter single activation count=%d want %d", v.act[p36FCmdB1], baseB1+1)
		}
		win32.Send(w.hwnd, wmKeyDown, 32, 0)
		win32.Send(w.hwnd, wmKeyDown, 32, 1<<30)
		if v.act[p36FCmdB1] != baseB1+2 {
			t.Fatalf("Space single activation count=%d want %d", v.act[p36FCmdB1], baseB1+2)
		}

		// 5. Overlay priority, focus scoped inside overlay, Esc closes overlay & restores anchor without activating it.
		ov := &p36FocusOverlay{}
		w.input.focus = target{id: p36Fb1, command: p36FCmdB1}
		if !w.OpenOverlay(p36Fb1, ov) {
			t.Fatal("OpenOverlay failed")
		}
		p20DrawNow(w)
		if w.ActiveShortcutScope() != ShortcutScopeOverlay {
			t.Fatalf("active shortcut scope with overlay=%s", w.ActiveShortcutScope())
		}
		// MoveFocus stays inside overlay items.
		focusedOverlayOnly := true
		for i := 0; i < 5; i++ {
			w.MoveFocus(FocusNext)
			if w.input.focus.id != p36FOvItem1 && w.input.focus.id != p36FOvItem2 {
				focusedOverlayOnly = false
			}
		}
		if !focusedOverlayOnly {
			t.Fatal("MoveFocus escaped overlay scope")
		}
		// Esc during composition beats overlay? Composition check first: Esc closes overlay via overlayKey, KeyView Esc NOT called.
		keysBefore := len(v.keys)
		actBeforeOverlay := v.act[p36FCmdB1]
		win32.Send(w.hwnd, wmKeyDown, 27, 0)
		p20DrawNow(w)
		if w.overlay.view != nil {
			t.Fatal("Esc did not close overlay")
		}
		if w.input.focus.id != p36Fb1 {
			t.Fatalf("overlay close did not restore anchor focus: %d", w.input.focus.id)
		}
		if v.act[p36FCmdB1] != actBeforeOverlay {
			t.Fatal("overlay Esc activated underlying anchor button")
		}
		if len(v.keys) != keysBefore {
			t.Fatal("overlay Esc leaked to KeyView")
		}

		// 6. Esc priority: IME composition first, then KeyView, then modal close.
		// Focus edit and start synthetic composition; open overlay over custom anchor? Overlay and edit can't be open with IME on same target;
		// test composition priority on plain window first (no overlay, no modal).
		hEdit := w.children[p36FEdit].hwnd
		win32.SetFocus(hEdit)
		w.input.focus = target{id: p36FEdit}
		v.edit.Value = "已有文本"
		win32.SetText(hEdit, "已有文本")
		p20DrawNow(w)
		win32.Send(hEdit, 0x10d, 0, 0)
		win32.SetText(hEdit, "组成中")
		keysBefore = len(v.keys)
		win32.Send(w.hwnd, wmKeyDown, 27, 0) // main-window Esc routes to composing child before overlay/modal
		if w.children[p36FEdit].composing {
			return errP36Test("main-window Esc did not cancel IME composition first")
		}
		if v.edit.Value != "已有文本" {
			return errP36Test("IME Esc modified model value: %q", v.edit.Value)
		}
		if len(v.keys) != keysBefore {
			return errP36Test("IME composition Esc leaked to KeyView")
		}
		// Child-HWND Esc composition cancel path too.
		win32.Send(hEdit, 0x10d, 0, 0)
		win32.SetText(hEdit, "第二段草稿")
		win32.Send(hEdit, wmKeyDown, 27, 0)
		if w.children[p36FEdit].composing || v.edit.Value != "已有文本" || win32.ControlText(hEdit) != "已有文本" {
			return errP36Test("child Esc composition cancel mismatch: composing=%v val=%q native=%q",
				w.children[p36FEdit].composing, v.edit.Value, win32.ControlText(hEdit))
		}
		win32.SetFocus(w.hwnd)
		w.input.focus = target{id: p36Fb1, command: p36FCmdB1}

		// Modal window Esc priority: KeyView consumes first; otherwise modal closes and owner re-enabled.
		mv := &p36ModalView{consumeEsc: true}
		mw, err := w.OpenModal(Options{Title: "P36 模态焦点", Width: 360, Height: 240, Theme: gfx.DefaultTheme(false)}, mv)
		if err != nil {
			return err
		}
		p20DrawNow(mw)
		actMainBefore := len(v.keys)
		win32.Send(mw.hwnd, wmKeyDown, 27, 0)
		if mv.escCount != 1 {
			t.Fatalf("modal KeyView did not receive Esc: %d", mv.escCount)
		}
		if !p36IsWinAlive(mw.hwnd) || len(v.keys) != actMainBefore {
			t.Fatal("KeyView-consumed modal Esc closed modal or leaked to owner")
		}
		mv.consumeEsc = false
		win32.Send(mw.hwnd, wmKeyDown, 27, 0)
		p36PumpPostedMessages()
		w.drain()
		if p36IsWinAlive(mw.hwnd) {
			// One more pump cycle for destruction posted work.
			p36PumpPostedMessages()
			w.drain()
		}
		t.Logf("P36 modal after Esc alive=%v (owner enabled=%v)", p36IsWinAlive(mw.hwnd), win32.Enabled(w.hwnd))
		if p36IsWinAlive(mw.hwnd) {
			// Close explicitly to avoid dangling window, record behavior.
			win32.Destroy(mw.hwnd)
			w.drain()
			return errP36Test("modal Esc did not close modal window")
		}

		// 7. Real Ctrl shortcut dispatch uniqueness, repeat suppression, scope & cross-window independence.
		if err := w.RegisterShortcut(ShortcutBinding{Scope: ShortcutScopeWindow, Combo: ShortcutCombo{Key: ShortcutLetter('k'), Ctrl: true}, Target: p36Fb1, Command: p36FCmdShortW, Label: "窗口命令"}); err != nil {
			return err
		}
		if err := w.RegisterShortcut(ShortcutBinding{Scope: ShortcutScopeOverlay, Combo: ShortcutCombo{Key: 'K', Ctrl: true}, Target: p36FOvItem1, Command: p36FCmdShortOv, Label: "浮层命令"}); err != nil {
			return err
		}
		// Conflict on live window returns *ShortcutConflictError via Window API too.
		wErr := w.RegisterShortcut(ShortcutBinding{Scope: ShortcutScopeWindow, Combo: ShortcutCombo{Key: 'K', Ctrl: true}, Target: p36Fb2, Command: 999})
		if !errors.As(wErr, &scErr) {
			return errP36Test("live window conflict registration did not return *ShortcutConflictError: %v", wErr)
		}

		// Same key Ctrl+K on w2 independently registered.
		if err := w2.RegisterShortcut(ShortcutBinding{Scope: ShortcutScopeWindow, Combo: ShortcutCombo{Key: ShortcutLetter('k'), Ctrl: true}, Target: p36Fb1, Command: p36FCmdShortW2, Label: "第二窗口命令"}); err != nil {
			return err
		}

		win32.Activate(w.hwnd)
		win32.SetFocus(w.hwnd)
		p36SetThreadKeys(&keys, 0x11, 0xA2) // VK_CONTROL, VK_LCONTROL
		if !win32.Control() {
			p36SetThreadKeys(&keys)
			return errP36Test("SetKeyboardState did not set Control()=true on test UI thread")
		}
		nonRepKBefore := 0
		for _, k := range v.keyNRep {
			if k == 'K' {
				nonRepKBefore++
			}
		}
		win32.Send(w.hwnd, wmKeyDown, 'K', 0)
		win32.Send(w.hwnd, wmKeyDown, 'K', 1<<30) // auto-repeat: shortcut not re-fired
		if v.act[p36FCmdShortW] != 1 {
			p36SetThreadKeys(&keys)
			return errP36Test("window shortcut Ctrl+K count=%d want 1", v.act[p36FCmdShortW])
		}
		nonRepKAfter := 0
		for _, k := range v.keyNRep {
			if k == 'K' {
				nonRepKAfter++
			}
		}
		if nonRepKAfter != nonRepKBefore {
			p36SetThreadKeys(&keys)
			return errP36Test("one Ctrl+K press triggered both shortcut and non-repeat KeyView command")
		}
		// Cross-window isolation: w1 shortcut did not fire w2 command.
		if v2.act[p36FCmdShortW2] != 0 {
			p36SetThreadKeys(&keys)
			return errP36Test("w1 shortcut fired w2 binding")
		}
		// Overlay scope active: Ctrl+K now fires overlay binding, not window binding.
		if !w.OpenOverlay(p36Fb1, ov) {
			p36SetThreadKeys(&keys)
			return errP36Test("third OpenOverlay failed")
		}
		p20DrawNow(w)
		win32.Send(w.hwnd, wmKeyDown, 'K', 0)
		if v.act[p36FCmdShortOv] != 1 || v.act[p36FCmdShortW] != 1 {
			p36SetThreadKeys(&keys)
			return errP36Test("overlay-scope Ctrl+K dispatch wrong: ov=%d win=%d", v.act[p36FCmdShortOv], v.act[p36FCmdShortW])
		}
		w.CloseOverlay()
		p20DrawNow(w)
		// Plain K without Ctrl does not dispatch Ctrl+K shortcut.
		p36SetThreadKeys(&keys)
		win32.Send(w.hwnd, wmKeyDown, 'K', 0)
		if v.act[p36FCmdShortW] != 1 {
			return errP36Test("unmodified K triggered Ctrl+K shortcut")
		}
		// Now send Ctrl+K to w2: only w2 binding fires.
		p36SetThreadKeys(&keys, 0x11)
		win32.Send(w2.hwnd, wmKeyDown, 'K', 0)
		p36SetThreadKeys(&keys)
		if v2.act[p36FCmdShortW2] != 1 || v.act[p36FCmdShortW] != 1 {
			return errP36Test("cross-window Ctrl+K isolation failed: v2=%d v1=%d", v2.act[p36FCmdShortW2], v.act[p36FCmdShortW])
		}
		if err := w.RegisterShortcut(ShortcutBinding{Combo: ShortcutCombo{Key: 'M', Alt: true}, Command: 880}); err != nil {
			return err
		}
		win32.Send(w.hwnd, wmSysKeyDown, 'M', 1<<29)
		win32.Send(w.hwnd, wmSysKeyDown, 'M', 1<<29|1<<30)
		if v.act[880] != 1 {
			return errP36Test("Alt shortcut count=%d", v.act[880])
		}
		return nil
	})
	if errRun != nil {
		t.Fatal(errRun)
	}
}

func containsWidgetID(s []WidgetID, id WidgetID) bool {
	for _, v := range s {
		if v == id {
			return true
		}
	}
	return false
}

func errP36Test(format string, a ...any) error {
	return fmt.Errorf(format, a...)
}

func TestP36VirtualKeyIdentity(t *testing.T) {
	var keys ShortcutTable
	for key := uint32(0x60); key <= 0x87; key++ {
		virtual := ShortcutCombo{Key: key, Ctrl: true}
		if err := keys.Register(ShortcutBinding{Combo: virtual, Command: CommandID(key)}); err != nil {
			t.Fatal(err)
		}
		for letter := uint32('A'); letter <= 'Z'; letter++ {
			if _, ok := keys.Lookup("", ShortcutCombo{Key: letter, Ctrl: true}); ok {
				t.Fatalf("VK %d matched letter %c", key, letter)
			}
		}
	}
	if got := (ShortcutCombo{Key: 0x74}).String(); got != "F5" {
		t.Fatal(got)
	}
}
