package main

import (
	"runtime"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"

	"opstool/internal/sqlstore"
)

// recoveryTestWindow 创建一个真实可见、可最小化/还原的顶层 HWND，并让
// nativeWindowProc 的输入路径可以直接在该窗口上回归。窗口类使用 STATIC，
// 避免无 Scintilla/资源环境时触发完整工作台绘制。
func recoveryTestWindow(t *testing.T) *nativeWindow {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	d := &nativeWindow{
		dpi: 96, baseDPI: 96, thread: windows.GetCurrentThreadId(),
		app: newAppState(), explorerV4: true,
	}
	d.app.theme = newTheme(false)
	d.app.module = moduleHome
	d.app.settings.CloseConfirm = true
	d.app.sessions = nil
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.instance = wapi.GetModuleHandleW("")
	d.hwnd = wapi.CreateWindowEx(0, "STATIC", "OpsTool window recovery test", 0x00CF0000,
		120, 120, 1000, 760, 0, 0, d.instance, 0)
	if d.hwnd == 0 {
		d.painter.release()
		t.Fatal("cannot create recovery test window")
	}
	d.ready = true
	prev := nativeUI
	nativeUI = d
	t.Cleanup(func() {
		d.closeConfirm()
		d.closeModal()
		d.closePopup()
		d.stopWorkspaceActivationListener()
		nativeUI = prev
		wapi.DestroyWindow(d.hwnd)
		d.painter.release()
	})
	wapi.ShowWindow(d.hwnd, xcc.SW_SHOW)
	pumpMessages()
	return d
}

func confirmRectInsideWork(t *testing.T, d *nativeWindow) wapi.RECT {
	t.Helper()
	var r wapi.RECT
	if !wapi.GetWindowRect(d.confirm.hwnd, &r) {
		t.Fatal("confirm window has no window rect")
	}
	work := monitorInfo(d.hwnd).RcWork
	if r.Left < work.Left || r.Top < work.Top || r.Right > work.Right || r.Bottom > work.Bottom {
		t.Fatalf("confirm rect %+v is outside monitor work %+v", r, work)
	}
	return r
}

func confirmHasNoActivateStyle(t *testing.T, d *nativeWindow) {
	t.Helper()
	ex := wapi.GetWindowLongPtrW(d.confirm.hwnd, -20) // GWL_EXSTYLE
	if ex&0x08000000 != 0 {                           // WS_EX_NOACTIVATE
		t.Fatalf("confirm %d still has WS_EX_NOACTIVATE: %#x", d.confirm.kind, ex)
	}
	if ex&0x00000080 == 0 { // WS_EX_TOOLWINDOW
		t.Fatalf("confirm %d lost WS_EX_TOOLWINDOW: %#x", d.confirm.kind, ex)
	}
}

func minimizeRecoveryWindow(d *nativeWindow) {
	wapi.ShowWindow(d.hwnd, xcc.SW_MINIMIZE)
	pumpMessages()
}

func TestMinimizedCloseRestoresAndPlacesConfirmOnScreen(t *testing.T) {
	d := recoveryTestWindow(t)
	minimizeRecoveryWindow(d)
	if !isWindowMinimized(d.hwnd) {
		t.Skip("test desktop cannot minimize the recovery window")
	}
	nativeWindowProc(d.hwnd, wmClose, 0, 0)
	if !d.confirm.open || d.confirm.kind != 6 {
		t.Fatalf("minimized close did not open exit confirmation: %+v", d.confirm)
	}
	if isWindowMinimized(d.hwnd) {
		t.Fatal("main window stayed minimized after opening confirmation")
	}
	confirmRectInsideWork(t, d)
	confirmHasNoActivateStyle(t, d)
	if !wapi.IsWindowVisible(d.confirm.hwnd) {
		t.Fatal("exit confirmation is not visible")
	}
	wapi.SendMessageW(d.confirm.hwnd, 0x0100 /* WM_KEYDOWN */, uintptr(vkEscape), 0)
	if d.confirm.open {
		t.Fatal("Esc did not cancel exit confirmation")
	}
	if !isWindowEnabledTest(d.hwnd) {
		t.Fatal("main window stayed disabled after Esc")
	}
}

func TestMinimizedDirtyExitConfirmRestoresMainWindow(t *testing.T) {
	d := recoveryTestWindow(t)
	s := &session{id: 1, name: "dirty-recovery.sql"}
	s.savedHash, s.text = sessionTextHash("SELECT 1"), "SELECT 2"
	d.app.sessions = []*session{s}
	d.app.active = 0
	minimizeRecoveryWindow(d)
	if !isWindowMinimized(d.hwnd) {
		t.Skip("test desktop cannot minimize the recovery window")
	}
	nativeWindowProc(d.hwnd, wmClose, 0, 0)
	if !d.confirm.open || d.confirm.kind != 2 {
		t.Fatalf("dirty exit did not open kind 2 confirmation: %+v", d.confirm)
	}
	if isWindowMinimized(d.hwnd) {
		t.Fatal("dirty exit left main window minimized")
	}
	confirmRectInsideWork(t, d)
	confirmHasNoActivateStyle(t, d)
	d.confirmAccepted()
	if !d.closeConfirmed || d.confirm.open {
		t.Fatalf("confirmAccepted did not enter close flow: confirmed=%v open=%v", d.closeConfirmed, d.confirm.open)
	}
	// confirmAccepted posts wmClose; remove that queued test message then drive
	// the native handler explicitly to verify the close-pending contract.
	for {
		var msg wapi.MSG
		if !wapi.PeekMessage(&msg, d.hwnd, wmClose, wmClose, 1) {
			break
		}
	}
	d.started = time.Now()
	nativeWindowProc(d.hwnd, wmClose, 0, 0)
	d.started = time.Time{}
	if !d.closePending {
		t.Fatal("confirmed dirty exit did not enter closePending")
	}
	if !isWindowEnabledTest(d.hwnd) {
		t.Fatal("main window is disabled after confirmed dirty exit")
	}
}

func TestCloseWhileExitConfirmOpenReassertsVisibleConfirm(t *testing.T) {
	d := recoveryTestWindow(t)
	nativeWindowProc(d.hwnd, wmClose, 0, 0)
	if !d.confirm.open || d.confirm.kind != 6 {
		t.Fatalf("initial exit confirmation missing: %+v", d.confirm)
	}
	oldHwnd := d.confirm.hwnd
	wapi.SetWindowPos(oldHwnd, 0, -32000, -32000, d.confirm.w, d.confirm.h, 0x0014)
	minimizeRecoveryWindow(d)
	nativeWindowProc(d.hwnd, wmClose, 0, 0)
	if !d.confirm.open || d.confirm.hwnd != oldHwnd {
		t.Fatalf("second wmClose created an orphan or lost confirmation: old=%#x now=%#x open=%v",
			oldHwnd, d.confirm.hwnd, d.confirm.open)
	}
	if isWindowMinimized(d.hwnd) {
		t.Fatal("second wmClose did not restore minimized main window")
	}
	confirmRectInsideWork(t, d)
	if !wapi.IsWindowVisible(oldHwnd) {
		t.Fatal("reasserted exit confirmation is not visible")
	}
}

func TestSnippetConfirmRestoresMinimizedOwner(t *testing.T) {
	d := recoveryTestWindow(t)
	d.shortcutStore = sqlstore.OpenFavorites(t.TempDir() + "/sql_shortcuts.json")
	t.Cleanup(func() { d.closeSnippetConfirm(); d.closeSnippetManager() })
	d.openSnippetManager()
	owner := d.snippetMgr.hwnd
	if owner == 0 {
		t.Fatal("missing manager")
	}
	wapi.ShowWindow(owner, xcc.SW_MINIMIZE)
	if !isWindowMinimized(owner) {
		t.Fatal("manager did not minimize")
	}
	d.openSnippetConfirm("test", "1")
	if isWindowMinimized(owner) || !wapi.IsWindowVisible(owner) || !wapi.IsWindowVisible(d.snippetConfirm.hwnd) {
		t.Fatal("manager and confirmation must both be visible and restored")
	}
}

func TestCloseWhileSnippetPopupsOpenClosesTopPopup(t *testing.T) {
	d := recoveryTestWindow(t)
	d.shortcutStore = sqlstore.OpenFavorites(t.TempDir() + "/sql_shortcuts.json")
	s := &session{id: 1, name: "q.sql", view: defaultView()}
	d.app.sessions = []*session{s}
	d.app.active = 0
	t.Cleanup(func() {
		d.closeSnippetConfirm()
		d.closeSnippetDialog()
		d.closeSnippetManager()
	})
	d.openSnippetManager()
	if !d.snippetMgr.open || d.snippetMgr.hwnd == 0 {
		t.Fatal("snippet manager did not open")
	}
	d.openSnippetDialog(sqlstore.FavoriteItem{Title: "t", SQL: "SELECT 1"})
	if !d.snippetDlg.open || d.snippetDlg.hwnd == 0 {
		t.Fatal("snippet dialog did not open")
	}
	d.openSnippetConfirm("t", "1")
	if !d.snippetConfirm.open || d.snippetConfirm.hwnd == 0 {
		t.Fatal("snippet confirm did not open")
	}
	// Topmost popup closes first; the main exit confirmation must not appear.
	nativeWindowProc(d.hwnd, wmClose, 0, 0)
	if d.snippetConfirm.open || !d.snippetDlg.open || !d.snippetMgr.open {
		t.Fatal("first wmClose must close only the snippet confirm")
	}
	if d.confirm.open {
		t.Fatal("wmClose triggered main exit confirmation while snippet popups were open")
	}
	nativeWindowProc(d.hwnd, wmClose, 0, 0)
	if d.snippetDlg.open || !d.snippetMgr.open || d.confirm.open {
		t.Fatal("second wmClose must close only the snippet dialog")
	}
	nativeWindowProc(d.hwnd, wmClose, 0, 0)
	if d.snippetMgr.open || d.confirm.open || !isWindowEnabledTest(d.hwnd) {
		t.Fatal("third wmClose must close the snippet manager and restore the main window")
	}
}

func TestActivateAppHealsStrandedDisabledMainWindow(t *testing.T) {
	d := recoveryTestWindow(t)
	procEnableWindow.Call(d.hwnd, 0)
	if isWindowEnabledTest(d.hwnd) {
		t.Fatal("precondition: main window should be disabled")
	}
	nativeWindowProc(d.hwnd, 0x001C /* WM_ACTIVATEAPP */, 1, 0)
	if !isWindowEnabledTest(d.hwnd) {
		t.Fatal("WM_ACTIVATEAPP did not heal a stranded disabled main window")
	}
}

func TestClampRectToMonitorWorkHandlesOffscreenCoords(t *testing.T) {
	d := recoveryTestWindow(t)
	work := monitorInfo(d.hwnd).RcWork
	workW, workH := work.Right-work.Left, work.Bottom-work.Top
	cases := []struct {
		x, y, w, h int32
	}{
		{-32000, -32000, 380, 300},
		{1 << 30, 1 << 30, 200, 100},
		{-100000, 100000, 500, 400},
		{-32000, 100000, 4000, 3000},
	}
	for _, tc := range cases {
		x, y := clampRectToMonitorWork(d.hwnd, tc.x, tc.y, tc.w, tc.h)
		if x < work.Left || x > work.Right || y < work.Top || y > work.Bottom {
			t.Fatalf("clamped origin (%d,%d) outside work %+v for input %+v", x, y, work, tc)
		}
		if tc.w <= workW && tc.h <= workH {
			if x < work.Left || y < work.Top || x+tc.w > work.Right || y+tc.h > work.Bottom {
				t.Fatalf("clamped rect (%d,%d,%d,%d) outside work %+v", x, y, tc.w, tc.h, work)
			}
		}
	}
}

func TestSingleInstanceWakeupSignalRestoresMinimizedWindow(t *testing.T) {
	d := recoveryTestWindow(t)
	dir := t.TempDir()
	if err := d.startWorkspaceActivationListener(dir); err != nil {
		t.Fatalf("start activation listener: %v", err)
	}
	t.Cleanup(d.stopWorkspaceActivationListener)
	minimizeRecoveryWindow(d)
	if !isWindowMinimized(d.hwnd) {
		t.Skip("test desktop cannot minimize the recovery window")
	}
	if !wakeExistingWorkspaceInstance(dir) {
		t.Fatal("wakeExistingWorkspaceInstance could not signal listener")
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		d.drainPending()
		pumpMessages()
		if !isWindowMinimized(d.hwnd) && wapi.IsWindowVisible(d.hwnd) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if isWindowMinimized(d.hwnd) {
		t.Fatal("external wakeup signal did not restore minimized window")
	}
	if !wapi.IsWindowVisible(d.hwnd) {
		t.Fatal("main window is not visible after external wakeup")
	}
}
