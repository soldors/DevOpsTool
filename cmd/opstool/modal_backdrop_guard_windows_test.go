package main

// modal_backdrop_guard_windows_test.go · 遮罩点击守卫回归。
//
// 点击模态遮罩（左/右/中键按下与抬起）不得关闭任何模态弹窗或丢失输入；
// WM_MOUSEACTIVATE 必须返回 MA_NOACTIVATE，避免抢走弹窗内 EDIT 的焦点。
// 模态弹窗只能通过取消按钮、右上角 × 或 Esc 关闭。

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/sqlstore"
)

func newModalBackdropGuardWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	wapi.SetWindowPos(d.hwnd, 0, 120, 120, 1000, 720, 0x0040|0x0004)
	t.Cleanup(func() {
		d.closeSnippetDialog()
		d.closeModal()
		d.closeConfirm()
		pumpMessages()
	})
	return d
}

func modalAboveBackdrop(modal, backdrop uintptr) bool {
	for w, steps := modal, 0; w != 0 && steps < 64; steps++ {
		next, _, _ := modalGetWindow.Call(w, 2 /*GW_HWNDNEXT*/)
		if next == backdrop {
			return true
		}
		if next == 0 {
			break
		}
		w = next
	}
	return false
}

func sendBackdropClicks(t *testing.T, backdrop uintptr) {
	t.Helper()
	if backdrop == 0 {
		t.Fatal("missing modal backdrop")
	}
	if got := wapi.SendMessageW(backdrop, 0x0021 /*WM_MOUSEACTIVATE*/, 0, 0); got != 3 {
		t.Fatalf("WM_MOUSEACTIVATE returned %d, want 3 (MA_NOACTIVATE)", got)
	}
	for _, msg := range []uint32{
		0x0201, // WM_LBUTTONDOWN
		0x0202, // WM_LBUTTONUP
		0x0204, // WM_RBUTTONDOWN
		0x0205, // WM_RBUTTONUP
		0x0207, // WM_MBUTTONDOWN
		0x0208, // WM_MBUTTONUP
	} {
		wapi.SendMessageW(backdrop, msg, 0, 0)
	}
}

func TestBackdropClickDoesNotDismissModalsOrLoseInput(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	t.Run("connection", func(t *testing.T) {
		d := newModalBackdropGuardWindow(t)
		d.openConnectionDialog()
		if !d.modal.open || d.modal.kind != modalConn || d.modal.hwnd == 0 || d.modal.backdrop == 0 {
			t.Fatal("connection modal did not open")
		}
		dialog, backdrop := d.modal.hwnd, d.modal.backdrop
		if len(d.modal.connEdits) == 0 || d.modal.connEdits[0] == 0 {
			t.Fatal("connection modal has no native input")
		}
		edit := d.modal.connEdits[0]
		wapi.SendMessageW(edit, 0x000C /*WM_SETTEXT*/, 0, uintptrOfUTF16("111"))
		sendBackdropClicks(t, backdrop)
		if !d.modal.open || d.modal.hwnd != dialog || d.modal.backdrop != backdrop {
			t.Fatal("backdrop click dismissed or replaced the connection modal")
		}
		if got := nativeEditText(edit); got != "111" {
			t.Fatalf("connection input lost after backdrop click: %q", got)
		}
		wapi.SendMessageW(dialog, wapi.WM_KEYDOWN, vkEscape, 0)
		if d.modal.open || d.modal.hwnd != 0 {
			t.Fatal("Esc did not close the connection modal")
		}
		if !isWindowEnabledTest(d.hwnd) {
			t.Fatal("main window must be enabled after closing the connection modal")
		}
	})

	t.Run("ssh-host", func(t *testing.T) {
		d := newModalBackdropGuardWindow(t)
		d.app.module = moduleSSH
		d.openSSHHostForm()
		if !d.modal.open || d.modal.kind != modalSSHHost || d.modal.winuiWin == nil || d.modal.sshHostUI == nil {
			t.Fatal("SSH host modal did not open")
		}
		if d.modal.winuiWin.Snapshot() == nil {
			t.Fatal("SSH host modal snapshot failed")
		}
		edits := p30EditsByClientY(t, d)
		if len(edits) == 0 {
			t.Fatal("SSH host modal has no native input")
		}
		edit := edits[0]
		p19SetEditText(edit, "111")
		// WinUI owned 弹窗无独立遮罩窗：遮罩语义 = 被禁用的属主窗必须吞掉点击。
		for _, msg := range []uint32{0x0201, 0x0202, 0x0204, 0x0205, 0x0207, 0x0208} {
			wapi.SendMessageW(d.hwnd, msg, 0, 0)
		}
		if !d.modal.open || d.modal.sshHostUI == nil {
			t.Fatal("owner-area click dismissed or replaced the SSH host modal")
		}
		if got := nativeEditText(edit); got != "111" {
			t.Fatalf("SSH host input lost after owner-area click: %q", got)
		}
		if got := nativeEditText(edit); got != "111" {
			t.Fatalf("SSH host edit rejected text: %q", got)
		}
		wapi.SendMessageW(snapshotOwnedModal(t, d), wapi.WM_KEYDOWN, vkEscape, 0)
		if d.modal.open || d.modal.winuiWin != nil {
			t.Fatal("Esc did not close the SSH host modal")
		}
		if !isWindowEnabledTest(d.hwnd) {
			t.Fatal("main window must be enabled after closing the SSH host modal")
		}
	})

	t.Run("generic-input-modal", func(t *testing.T) {
		d := newModalBackdropGuardWindow(t)
		d.showModal(modalInput, "新建表", "scope", "orders", "", false, "", "", "创建", nil)
		if !d.modal.open || d.modal.hwnd == 0 || d.modal.backdrop == 0 {
			t.Fatal("input modal did not open")
		}
		dialog, backdrop := d.modal.hwnd, d.modal.backdrop
		if d.modal.edit == 0 {
			t.Fatal("input modal has no native input")
		}
		wapi.SendMessageW(d.modal.edit, 0x000C, 0, uintptrOfUTF16("111"))
		sendBackdropClicks(t, backdrop)
		if !d.modal.open || d.modal.hwnd != dialog || d.modal.backdrop != backdrop {
			t.Fatal("backdrop click dismissed or replaced the input modal")
		}
		if got := nativeEditText(d.modal.edit); got != "111" {
			t.Fatalf("input modal text lost after backdrop click: %q", got)
		}
		wapi.SendMessageW(dialog, wapi.WM_KEYDOWN, vkEscape, 0)
		if d.modal.open || d.modal.hwnd != 0 {
			t.Fatal("Esc did not close the input modal")
		}
		if !isWindowEnabledTest(d.hwnd) {
			t.Fatal("main window must be enabled after closing the input modal")
		}
	})

	t.Run("confirm", func(t *testing.T) {
		d := newModalBackdropGuardWindow(t)
		d.showConfirm(2, "退出 OpsTool", "确定要退出 OpsTool 吗？", "退出", 0)
		if !d.confirm.open || d.confirm.hwnd == 0 || d.confirm.backdrop == 0 {
			t.Fatal("confirm dialog did not open")
		}
		dialog, backdrop := d.confirm.hwnd, d.confirm.backdrop
		sendBackdropClicks(t, backdrop)
		if !d.confirm.open || d.confirm.hwnd != dialog || d.confirm.backdrop != backdrop {
			t.Fatal("backdrop click dismissed or replaced the confirm dialog")
		}
		wapi.SendMessageW(dialog, wapi.WM_KEYDOWN, vkEscape, 0)
		if d.confirm.open || d.confirm.hwnd != 0 {
			t.Fatal("Esc did not close the confirm dialog")
		}
		if !isWindowEnabledTest(d.hwnd) {
			t.Fatal("main window must be enabled after closing the confirm dialog")
		}
	})

	t.Run("restore-z-order", func(t *testing.T) {
		d := newModalBackdropGuardWindow(t)
		d.openConnectionDialog()
		if !d.modal.open || d.modal.kind != modalConn || d.modal.hwnd == 0 || d.modal.backdrop == 0 {
			t.Fatal("connection modal did not open")
		}
		dialog, backdrop := d.modal.hwnd, d.modal.backdrop
		const raiseNoActivate = 0x0001 | 0x0002 | 0x0010 // SWP_NOSIZE|SWP_NOMOVE|SWP_NOACTIVATE
		wapi.SetWindowPos(backdrop, 0 /*HWND_TOP*/, 0, 0, 0, 0, raiseNoActivate)
		if modalAboveBackdrop(dialog, backdrop) {
			t.Fatal("precondition: backdrop was not forced above the modal")
		}
		if got := wapi.SendMessageW(backdrop, 0x0021 /*WM_MOUSEACTIVATE*/, 0, 0); got != 3 {
			t.Fatalf("WM_MOUSEACTIVATE returned %d, want 3", got)
		}
		if !modalAboveBackdrop(dialog, backdrop) {
			t.Fatal("WM_MOUSEACTIVATE did not restore the modal above the backdrop")
		}
		wapi.SetWindowPos(backdrop, 0, 0, 0, 0, 0, raiseNoActivate)
		if modalAboveBackdrop(dialog, backdrop) {
			t.Fatal("precondition: backdrop was not forced above the modal again")
		}
		wapi.SendMessageW(backdrop, 0x0201 /*WM_LBUTTONDOWN*/, 0, 0)
		if !modalAboveBackdrop(dialog, backdrop) {
			t.Fatal("WM_LBUTTONDOWN did not restore the modal above the backdrop")
		}
		if !d.modal.open || d.modal.hwnd != dialog {
			t.Fatal("backdrop click dismissed the modal while restoring z-order")
		}
		wapi.SendMessageW(dialog, wapi.WM_KEYDOWN, vkEscape, 0)
		if d.modal.open || !isWindowEnabledTest(d.hwnd) {
			t.Fatal("Esc did not close the modal and restore the main window")
		}
	})

	t.Run("snippet-dialog", func(t *testing.T) {
		d := newModalBackdropGuardWindow(t)
		d.openSnippetDialog(sqlstore.FavoriteItem{Title: "片段", SQL: "SELECT 1"})
		if !d.snippetDlg.open || d.snippetDlg.hwnd == 0 || d.snippetDlg.backdrop == 0 {
			t.Fatal("snippet dialog did not open")
		}
		dialog, backdrop := d.snippetDlg.hwnd, d.snippetDlg.backdrop
		if d.snippetDlg.titleEdit == 0 {
			t.Fatal("snippet dialog has no title input")
		}
		wapi.SendMessageW(d.snippetDlg.titleEdit, 0x000C, 0, uintptrOfUTF16("111"))
		sendBackdropClicks(t, backdrop)
		if !d.snippetDlg.open || d.snippetDlg.hwnd != dialog || d.snippetDlg.backdrop != backdrop {
			t.Fatal("backdrop click dismissed or replaced the snippet dialog")
		}
		if got := nativeEditText(d.snippetDlg.titleEdit); got != "111" {
			t.Fatalf("snippet title input lost after backdrop click: %q", got)
		}
		wapi.SendMessageW(dialog, wapi.WM_KEYDOWN, vkEscape, 0)
		if d.snippetDlg.open || d.snippetDlg.hwnd != 0 {
			t.Fatal("Esc did not close the snippet dialog")
		}
		if !isWindowEnabledTest(d.hwnd) {
			t.Fatal("main window must be enabled after closing the snippet dialog")
		}
	})
}
