package main

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/uitest"
	"github.com/twgh/xcgui/wapi"
)

func p19ActivateOwner(hwnd uintptr) {
	user32.NewProc("SetActiveWindow").Call(hwnd)
	wapi.SetFocus(hwnd)
}

func TestP19SSHVarsOwnedWindowBehaviorAndTargetGuard(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sshP2ResetHooks(t)
	d, sess := sshViewportNativeWindow(t)
	defer d.closeModal()
	defer func() {
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()
	if h := d.sshHostByID("h1"); h != nil {
		h.env = envTest
	}
	var writes []string
	oldHook := sshTestWriteSessionHook
	defer func() { sshTestWriteSessionHook = oldHook }()
	sshTestWriteSessionHook = func(id int, data []byte) bool {
		writes = append(writes, string(data))
		return true
	}
	snippet := sshSnippet{Name: "Deploy", Command: "echo {{name:world}} {{name}} {{n:2}}", Group: "ops"}

	p19ActivateOwner(d.hwnd)
	d.openSSHSnippetVarsModal(snippet, sess)
	if !d.modal.open || d.modal.kind != modalSSHSnippetVars || d.modal.snippetVars == nil || d.modal.winuiWin == nil {
		t.Fatal("variables modal did not open as a WinUI owned window")
	}
	st := d.modal.snippetVars
	if d.modal.title != "填写命令片段变量" || d.modal.width != d.px(580) || d.modal.height != d.px(sshSnippetVarsModalHeightDip(2)) {
		t.Fatalf("modal geometry/title changed: %q %dx%d", d.modal.title, d.modal.width, d.modal.height)
	}
	snapshotOwnedModal(t, d)
	if len(st.vars) != 2 || st.vars[0].Name != "name" || st.vars[1].Name != "n" ||
		st.vars[0].Default != "world" || st.vars[1].Default != "2" {
		t.Fatalf("parsed variables changed: %+v", st.vars)
	}
	edits := p19OwnedModalEdits(t, d)
	if len(edits) != 2 || nativeEditText(edits[0]) != "world" || nativeEditText(edits[1]) != "2" {
		t.Fatalf("native edits/defaults missing: %d %q/%q", len(edits), nativeEditText(edits[0]), nativeEditText(edits[1]))
	}
	if p19FocusWindow() != edits[0] {
		t.Fatalf("initial focus=%x want first variable edit %x", p19FocusWindow(), edits[0])
	}
	// Tab/Shift+Tab traverse the native variable edits in order.
	p19SendKey(edits[0], vkTabKey, 0)
	_ = d.modal.winuiWin.Snapshot()
	if p19FocusWindow() != edits[1] {
		t.Fatalf("Tab focus=%x want second variable edit %x", p19FocusWindow(), edits[1])
	}
	p19SetShiftState(true)
	p19SendKey(edits[1], vkTabKey, 0)
	p19SetShiftState(false)
	_ = d.modal.winuiWin.Snapshot()
	if p19FocusWindow() != edits[0] {
		t.Fatalf("Shift+Tab focus=%x want first variable edit %x", p19FocusWindow(), edits[0])
	}
	// Stable widget IDs/drafts: repeated snapshots must not remount the edit.
	if d.modal.winuiWin.Snapshot() == nil || p19OwnedModalEdits(t, d)[0] != edits[0] {
		t.Fatal("first variable edit was remounted across redraws")
	}
	p19SetEditText(edits[0], "hi")
	p19SetEditText(edits[1], "3")
	p19WaitUntil(t, 500*time.Millisecond, func() bool { return d.sshSnippetVarsExpanded() == "echo hi hi 3" }, "live preview did not follow native edits")
	if len(writes) != 0 {
		t.Fatalf("typing sent command: %q", writes)
	}

	// Enter during IME composition is not a submit; the first Esc cancels the
	// composition, and only the second (non-composing) Esc closes the modal.
	wapi.SendMessageW(edits[0], 0x010D, 0, 0) // WM_IME_STARTCOMPOSITION
	p19SendKey(edits[0], vkReturn, 0)
	if !d.modal.open || len(writes) != 0 {
		t.Fatalf("composing Enter submitted/closed: open=%v writes=%q", d.modal.open, writes)
	}
	p19SendKey(edits[0], vkEscape, 0)
	if !d.modal.open || nativeEditText(edits[0]) != "hi" {
		t.Fatalf("first Esc during composition closed or lost draft: open=%v text=%q", d.modal.open, nativeEditText(edits[0]))
	}
	wapi.SendMessageW(edits[0], 0x010E, 0, 0) // WM_IME_ENDCOMPOSITION
	// Enter on a variable performs the safe fill action (never execute).
	p19SendKey(edits[0], vkReturn, 0)
	if d.modal.open || d.modal.winuiWin != nil || !isWindowEnabledTest(d.hwnd) {
		t.Fatalf("Enter fill did not close/restore owner: open=%v enabled=%v", d.modal.open, isWindowEnabledTest(d.hwnd))
	}
	if len(writes) != 1 || writes[0] != "echo hi hi 3" {
		t.Fatalf("Enter fill writes=%q", writes)
	}
	if got := p19FocusWindow(); got != d.hwnd {
		t.Fatalf("focus after close=%x want owner=%x", got, d.hwnd)
	}
	if d.app.ssh.termFocus != sess.id {
		t.Fatalf("terminal focus=%d want %d", d.app.ssh.termFocus, sess.id)
	}

	// Explicit execute adds a carriage return and sends exactly once.
	writes = nil
	p19ActivateOwner(d.hwnd)
	d.openSSHSnippetVarsModal(snippet, sess)
	if !d.modal.open || d.modal.snippetVars == nil {
		t.Fatal("execute reopen failed")
	}
	clickOwnedModal(t, d, d.modal.snippetVars.okRect)
	if d.modal.open || len(writes) != 1 || writes[0] != "echo world world 2\r" {
		t.Fatalf("execute writes=%q open=%v", writes, d.modal.open)
	}

	// Reconnect (generation change) after opening: the modal closes but must
	// never redirect the command to the current/active session.
	writes = nil
	p19ActivateOwner(d.hwnd)
	d.openSSHSnippetVarsModal(snippet, sess)
	if !d.modal.open || d.modal.snippetVars == nil {
		t.Fatal("target-guard reopen failed")
	}
	st = d.modal.snippetVars
	edits = p19OwnedModalEdits(t, d)
	p19SetEditText(edits[0], "captured")
	sess.gen++
	clickOwnedModal(t, d, st.altRect)
	if d.modal.open || len(writes) != 0 {
		t.Fatalf("reconnected target received data: open=%v writes=%q", d.modal.open, writes)
	}
	if d.app.toast != "原目标已断开或重连，未发送" {
		t.Fatalf("reconnect toast=%q", d.app.toast)
	}
	// Duplicate action messages after teardown are ignored.
	st.action(false)
	d.sshSnippetVarsAction(true)
	if len(writes) != 0 {
		t.Fatalf("duplicate action sent: %q", writes)
	}
}

func TestP19SSHVarsLongFormFocusVisibilityAndClosePaths(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sshP2ResetHooks(t)
	d, sess := sshViewportNativeWindow(t)
	defer d.closeModal()
	var writes []string
	oldHook := sshTestWriteSessionHook
	defer func() { sshTestWriteSessionHook = oldHook }()
	sshTestWriteSessionHook = func(id int, data []byte) bool {
		writes = append(writes, string(data))
		return true
	}
	var cmd strings.Builder
	cmd.WriteString("deploy")
	for i := range 14 {
		cmd.WriteString(" --v")
		cmd.WriteString(itoa(i))
		cmd.WriteString("={{v")
		cmd.WriteString(itoa(i))
		cmd.WriteString(":d")
		cmd.WriteString(itoa(i))
		cmd.WriteString("}}")
	}
	snippet := sshSnippet{Name: "Long", Command: cmd.String()}
	p19ActivateOwner(d.hwnd)
	d.openSSHSnippetVarsModal(snippet, sess)
	if !d.modal.open || d.modal.snippetVars == nil {
		t.Fatal("long form did not open")
	}
	h := snapshotOwnedModal(t, d)
	st := d.modal.snippetVars
	if len(st.vars) != 14 || len(p19OwnedModalEdits(t, d)) == 0 {
		t.Fatalf("long form vars=%d", len(st.vars))
	}
	// Force a short viewport and verify wheel scrolling keeps the focused
	// native input visible and moves focus off clipped controls.
	mdpi := d.modal.winuiWin.DPI()
	wapi.MoveWindow(h, 0, 0, (580*mdpi+48)/96, (320*mdpi+48)/96, false)
	if d.modal.winuiWin.Snapshot() == nil || st.scroll.maxScroll <= 0 {
		t.Fatalf("short window did not become scrollable: visible=%d max=%d", st.scroll.visible, st.scroll.maxScroll)
	}
	// Make sure first visible edit has focus before scrolling.
	firstFocus := p19FocusWindow()
	if firstFocus == 0 {
		t.Fatal("no native edit focus in long form")
	}
	wapi.SendMessageW(h, 0x020A, uintptr(65536-120)<<16, 0)
	if st.scroll.scroll <= 0 {
		t.Fatal("wheel did not scroll long form")
	}
	if d.modal.winuiWin.Snapshot() == nil {
		t.Fatal("snapshot after wheel failed")
	}
	if st.focusIdx < st.scroll.scroll || st.focusIdx >= st.scroll.scroll+st.scroll.visible {
		t.Fatalf("focused input hidden after wheel: focus=%d scroll=%d visible=%d", st.focusIdx, st.scroll.scroll, st.scroll.visible)
	}
	focused := p19FocusWindow()
	if focused == 0 || !wapi.IsWindowVisible(focused) {
		t.Fatalf("focused edit hidden after wheel: hwnd=%x", focused)
	}
	// The visible input must accept text and publish it into the draft.
	p19SetEditText(focused, "visible-value")
	if d.modal.snippetVars == nil || st.edits[st.focusIdx].Value != "visible-value" {
		t.Fatalf("focused reused edit did not update draft: idx=%d val=%q", st.focusIdx, st.edits[st.focusIdx].Value)
	}
	// Scroll to the end; last row/preview must be reachable.
	for i := range 40 {
		wapi.SendMessageW(h, 0x020A, uintptr(65536-120)<<16, 0)
		_ = i
	}
	if d.modal.winuiWin.Snapshot() == nil || st.scroll.scroll != st.scroll.maxScroll || st.previewRect.Top >= st.body.Bottom {
		t.Fatalf("end scroll unreachable: scroll=%d max=%d preview=%+v body=%+v", st.scroll.scroll, st.scroll.maxScroll, st.previewRect, st.body)
	}
	if st.focusIdx < st.scroll.scroll || st.focusIdx >= st.scroll.scroll+st.scroll.visible {
		t.Fatalf("focused input hidden at end: focus=%d scroll=%d visible=%d", st.focusIdx, st.scroll.scroll, st.scroll.visible)
	}
	// Narrow reflow: footer buttons remain inside bounds and non-overlapping.
	wapi.MoveWindow(h, 0, 0, (320*mdpi+48)/96, (320*mdpi+48)/96, false)
	if d.modal.winuiWin.Snapshot() == nil {
		t.Fatal("narrow snapshot failed")
	}
	if st.altRect.Right > st.noRect.Left || st.noRect.Right > st.okRect.Left || st.okRect.Right > st.body.Right {
		t.Fatalf("narrow footer overlap: fill=%+v cancel=%+v execute=%+v", st.altRect, st.noRect, st.okRect)
	}
	// Non-composing Esc closes without sending or mutating data.
	if f := p19FocusWindow(); f != 0 {
		p19SendKey(f, vkEscape, 0)
	} else {
		p19SendKey(h, vkEscape, 0)
	}
	if d.modal.open || len(writes) != 0 || !isWindowEnabledTest(d.hwnd) {
		t.Fatalf("Esc close failed: open=%v writes=%q", d.modal.open, writes)
	}

	// WM_CLOSE, caption close (SC_CLOSE) and cancel button all close cleanly.
	for _, mode := range []string{"wmClose", "scClose", "cancel"} {
		p19ActivateOwner(d.hwnd)
		d.openSSHSnippetVarsModal(snippet, sess)
		if !d.modal.open || d.modal.snippetVars == nil {
			t.Fatalf("%s: reopen failed", mode)
		}
		h = snapshotOwnedModal(t, d)
		switch mode {
		case "wmClose":
			wapi.SendMessageW(h, wmClose, 0, 0)
		case "scClose":
			wapi.SendMessageW(h, 0x0112, 0xF060, 0)
		case "cancel":
			clickOwnedModal(t, d, d.modal.snippetVars.noRect)
		}
		if d.modal.open || len(writes) != 0 || !isWindowEnabledTest(d.hwnd) || p19FocusWindow() != d.hwnd {
			t.Fatalf("%s: modal did not restore owner cleanly: open=%v writes=%q focus=%x", mode, d.modal.open, writes, p19FocusWindow())
		}
	}
}

func TestP19SSHVarsOwnerCloseResetsState(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := polishModalWindow(t)
	d.openSSHSnippetVarsModal(sshSnippet{Name: "NoTarget", Command: "echo {{x:1}}"}, nil)
	if !d.modal.open || d.modal.snippetVars == nil {
		t.Fatal("owner-close fixture did not open")
	}
	snapshotOwnedModal(t, d)
	wapi.DestroyWindow(d.hwnd)
	if d.modal.open || d.modal.winuiWin != nil || d.modal.snippetVars != nil {
		t.Fatalf("owner destruction left modal state: open=%v state=%v", d.modal.open, d.modal.snippetVars != nil)
	}
}

func TestP19SSHVarsThemesDPIAndHandles(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sshP2ResetHooks(t)
	d, sess := sshViewportNativeWindow(t)
	defer d.closeModal()
	oldDPI := gDPI
	defer func() { gDPI = oldDPI }()
	d.app.settings.UIScale = 100
	snippet := sshSnippet{Name: "DPI", Command: "echo {{name:world}} {{n:2}}"}
	corner := map[bool][4]uint8{}

	openAndPaint := func(dark bool) (*sshSnippetVarsState, uintptr) {
		t.Helper()
		d.app.theme = newTheme(dark)
		p19ActivateOwner(d.hwnd)
		d.openSSHSnippetVarsModal(snippet, sess)
		if !d.modal.open || d.modal.snippetVars == nil || d.modal.winuiWin == nil {
			t.Fatalf("dark=%v: open failed", dark)
		}
		h := snapshotOwnedModal(t, d)
		st := d.modal.snippetVars
		edits := p19OwnedModalEdits(t, d)
		if len(edits) != 2 {
			t.Fatalf("dark=%v: native edits=%d", dark, len(edits))
		}
		p19SetEditText(edits[0], "draft")
		if shot := d.modal.winuiWin.Snapshot(); shot == nil {
			t.Fatalf("dark=%v: snapshot nil", dark)
		} else if corner[dark] == [4]uint8{} {
			r, g, b, _ := shot.RGBAAt(2, 2).RGBA()
			corner[dark] = [4]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 0}
		}
		return st, h
	}
	for _, dark := range []bool{false, true} {
		st, h := openAndPaint(dark)
		w := d.modal.winuiWin
		for _, dpi := range []int32{144, 192, 96} {
			d.onDpiChanged(uintptr(dpi), 0)
			wapi.MoveWindow(h, 0, 0, d.px(580), d.px(sshSnippetVarsModalHeightDip(2)), false)
			wapi.SendMessageW(h, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			if w.DPI() != dpi || w.Snapshot() == nil || d.dpi != dpi {
				t.Fatalf("dark=%v dpi=%d: host did not rescale: dpi=%d modal=%d", dark, dpi, w.DPI(), d.dpi)
			}
			edits := p19OwnedModalEdits(t, d)
			if len(edits) != 2 || !wapi.IsWindowVisible(edits[0]) || nativeEditText(edits[0]) != "draft" {
				t.Fatalf("dark=%v dpi=%d: native draft/visibility lost: edits=%d text=%q", dark, dpi, len(edits), nativeEditText(edits[0]))
			}
			if st.edits[0].Value != "draft" {
				t.Fatalf("dark=%v dpi=%d: host draft=%q", dark, dpi, st.edits[0].Value)
			}
			if flatEditBoundFont(edits[0]) == 0 {
				t.Fatalf("dark=%v dpi=%d: native edit has no bound font", dark, dpi)
			}
			if p19FocusWindow() != edits[0] {
				t.Fatalf("dark=%v dpi=%d: focus lost from first edit: focus=%x want=%x", dark, dpi, p19FocusWindow(), edits[0])
			}
			if st.editRects[0].Left != d.px(24) || st.editRects[0].Right != d.px(580)-d.px(24) {
				t.Fatalf("dark=%v dpi=%d: stale edit rect=%+v", dark, dpi, st.editRects[0])
			}
			x, y, cw, ch := p19ControlRect(edits[0], h)
			r := st.editRects[0]
			if int32(x) < r.Left || int32(y) < r.Top || int32(x)+int32(cw) > r.Right || int32(y)+int32(ch) > r.Bottom || cw <= 0 || ch <= 0 {
				t.Fatalf("dark=%v dpi=%d: native edit %d,%d %dx%d outside shell %+v", dark, dpi, x, y, cw, ch, r)
			}
		}
		d.closeModal()
	}
	if corner[false] == corner[true] {
		t.Fatalf("light and dark snapshots are identical: %v", corner)
	}

	cycle := func(i int) {
		t.Helper()
		dark := i%2 == 1
		d.app.theme = newTheme(dark)
		p19ActivateOwner(d.hwnd)
		d.openSSHSnippetVarsModal(snippet, sess)
		if !d.modal.open || d.modal.snippetVars == nil {
			t.Fatalf("cycle %d: open failed", i)
		}
		h := snapshotOwnedModal(t, d)
		st := d.modal.snippetVars
		w := d.modal.winuiWin
		// Real host resize messages 144 -> 192 -> 96 on every measured cycle.
		for _, dpi := range []int32{144, 192, 96} {
			d.onDpiChanged(uintptr(dpi), 0)
			wapi.MoveWindow(h, 0, 0, d.px(580), d.px(sshSnippetVarsModalHeightDip(2)), false)
			wapi.SendMessageW(h, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			if w.Snapshot() == nil {
				t.Fatalf("cycle %d dpi %d: snapshot nil", i, dpi)
			}
		}
		wapi.MoveWindow(h, 0, 0, d.px(580), d.px(320), false)
		wapi.SendMessageW(h, 0x020A, uintptr(65536-120)<<16, 0)
		_ = w.Snapshot()
		clickOwnedModal(t, d, st.noRect)
		if d.modal.open || !isWindowEnabledTest(d.hwnd) {
			t.Fatalf("cycle %d: close failed", i)
		}
	}
	for i := range 4 {
		cycle(i)
	}
	flushIconGDI.Call()
	beforeG, beforeU, err := uitest.StableHandleBaseline(func() (int, int) { return gdiHandleCount(), userHandleCount() })
	if err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		cycle(i)
	}
	flushIconGDI.Call()
	afterG, afterU := gdiHandleCount(), userHandleCount()
	t.Logf("P19 SSH vars 10 cycles: GDI %d -> %d, USER %d -> %d", beforeG, afterG, beforeU, afterU)
	if beforeG <= 0 || beforeU <= 0 || afterG > beforeG || afterU > beforeU {
		t.Fatalf("P19 SSH vars handle growth: GDI %d -> %d USER %d -> %d", beforeG, afterG, beforeU, afterU)
	}
}
