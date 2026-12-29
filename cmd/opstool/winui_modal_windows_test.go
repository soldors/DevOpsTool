package main

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/fxtest"
)

func snapshotOwnedModal(t *testing.T, d *nativeWindow) uintptr {
	t.Helper()
	w := d.modal.winuiWin
	if w == nil || !d.modal.open || isWindowEnabledTest(d.hwnd) || w.Snapshot() == nil {
		t.Fatal("missing owned frame or owner is still enabled")
	}
	hwnd, _, _ := getWindow.Call(d.hwnd, 6) // GW_ENABLEDPOPUP
	if hwnd == 0 || hwnd == d.hwnd {
		t.Fatal("no enabled owned modal")
	}
	return hwnd
}

func clickOwnedModal(t *testing.T, d *nativeWindow, r gfx.Rect) {
	t.Helper()
	hwnd := snapshotOwnedModal(t, d)
	if r.Right <= r.Left || r.Bottom <= r.Top {
		t.Fatalf("invalid button bounds: %+v", r)
	}
	point := uintptr((r.Left+r.Right)/2) | uintptr((r.Top+r.Bottom)/2)<<16
	wapi.SendMessageW(hwnd, 0x0201, 1, point)
	wapi.SendMessageW(hwnd, 0x0202, 0, point)
}

func TestWinUIModalTenRounds(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()
	d.ensureMainWindowVisibleForModal()
	focus := user32.NewProc("GetFocus")
	activate := user32.NewProc("SetActiveWindow")
	session := d.app.currentSession()
	session.explorer.hist = []explorerHistoryEntry{{sql: strings.Repeat("SELECT 123 AS 测试列 FROM DUAL; ", 100)}}
	checkClosed := func() {
		t.Helper()
		got, _, _ := focus.Call()
		if d.modal.open || d.modal.winuiWin != nil || !isWindowEnabledTest(d.hwnd) || got != d.hwnd {
			t.Fatalf("focus=%x want=%x, open=%v enabled=%v", got, d.hwnd, d.modal.open, isWindowEnabledTest(d.hwnd))
		}
	}
	cycle := func(i int) {
		t.Helper()
		err := host.Run(func(a *host.App) error {
			n := &confirmNotice{message: strings.Repeat("超长路径/", 60)}
			w, err := a.Open(noticeOptions("启动提示", 96, 500, 260, d.app.theme), n)
			if err != nil {
				return err
			}
			h, _, _ := user32.NewProc("GetActiveWindow").Call()
			if h == 0 || h == d.hwnd || w.Snapshot() == nil || n.maxScroll <= 0 {
				return errors.New("missing notice")
			}
			wapi.SendMessageW(h, 0x020A, uintptr(65536-120)<<16, 0)
			if n.scroll <= 0 {
				return errors.New("notice wheel did not scroll")
			}
			wapi.SendMessageW(h, wapi.WM_KEYDOWN, 27, 0)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}

		activate.Call(d.hwnd)
		wapi.SetFocus(d.hwnd)
		d.app.ssh.prompt = hostKeyPrompt{open: true, changed: i%2 == 1, host: "example.test", port: "22", algorithm: "ssh-ed25519", fingerprint: "SHA256:xyz"}
		if !d.openHostKeyModal() {
			t.Fatal("open fingerprint")
		}
		h := snapshotOwnedModal(t, d)
		if d.activeModalHWND() != h || !d.bringActiveModalToFront() || isWindowEnabledTest(d.hwnd) {
			t.Fatal("activation unlocked visible modal")
		}
		if i%2 == 0 {
			wapi.SendMessageW(h, wapi.WM_KEYDOWN, 27, 0)
		} else {
			d.confirmHostKey()
			if !d.modal.open || !d.app.ssh.prompt.changed {
				t.Fatal("accepted changed fingerprint")
			}
			snap := d.modal.winuiWin.Snapshot()
			dpi := d.modal.winuiWin.DPI()
			buttons := hostKeyButtons(true, int32(snap.Bounds().Dx()), int32(snap.Bounds().Dy()), func(n int32) int32 { return (n*dpi + 48) / 96 })
			if len(buttons) != 1 || buttons[0].cmd != hostKeyReject {
				t.Fatal("changed key must only allow dismissal")
			}
			clickOwnedModal(t, d, buttons[0].rect)
		}
		if d.app.ssh.prompt.open {
			t.Fatal("prompt survived rejection")
		}
		checkClosed()

		if !d.openHistoryDetailModal(session, 0) {
			t.Fatal("open history")
		}
		h = snapshotOwnedModal(t, d)
		st := d.modal.historyDetail
		wapi.SendMessageW(h, wapi.WM_KEYDOWN, 35, 0)
		if st.scroll <= 0 || st.scroll != st.maxScroll || strings.Join(st.lines, "") != st.h.sql {
			t.Fatal("long SQL inaccessible")
		}
		clickOwnedModal(t, d, st.closeR)
		checkClosed()

		d.deps = dependencyState{Active: true, Loading: true, Object: "orders"}
		if !d.openDepsModal() {
			t.Fatal("open dependencies")
		}
		h = snapshotOwnedModal(t, d)
		d.deps.ReferencedBy = make([]dependencyRow, 50)
		d.deps.Loading = false
		d.invalidateDepsModal()
		if snapshotOwnedModal(t, d) != h || d.modal.depsModal.maxScroll <= 0 {
			t.Fatal("dependency refresh lost frame")
		}
		wapi.SendMessageW(h, wmClose, 0, 0)
		checkClosed()
		if d.deps.Active || d.modal.depsModal != nil {
			t.Fatal("dependencies remained active")
		}
	}
	cycle(0)
	cycle(1)
	flushIconGDI.Call()
	g, u := gdiHandleCount(), userHandleCount()
	for i := range 10 {
		cycle(i)
	}
	flushIconGDI.Call()
	g2, u2 := gdiHandleCount(), userHandleCount()
	t.Logf("10 cycles GDI %d -> %d USER %d -> %d", g, g2, u, u2)
	if g == 0 || u == 0 || g2 > g || u2 > u {
		t.Fatal("modal handle growth or unavailable counters")
	}
}

func TestDepsModalReceivesPostedResults(t *testing.T) {
	d, _ := sshViewportNativeWindow(t) // nativeWindowProc handles wmUserEvent on this owner.
	defer d.closeModal()
	d.deps = dependencyState{Active: true, Loading: true, epoch: 1, Object: "sales.orders"}
	if !d.openDepsModal() {
		t.Fatal("open dependencies")
	}
	h := snapshotOwnedModal(t, d)
	d.deps.epoch++
	if !d.openDepsModal() || snapshotOwnedModal(t, d) != h {
		t.Fatal("refresh replaced window")
	}
	posted := make(chan struct{})
	go func() {
		d.postToUI(func() {
			d.deps.Loading = false
			d.deps.DependsOn = make([]dependencyRow, 50)
			d.invalidateDepsModal()
		})
		close(posted)
	}()
	<-posted
	var msg wapi.MSG
	if !wapi.PeekMessage(&msg, d.hwnd, wmUserEvent, wmUserEvent, 1) {
		t.Fatal("owner wakeup missing")
	}
	wapi.DispatchMessage(&msg)
	if snapshotOwnedModal(t, d) != h || d.deps.Loading || d.modal.depsModal.maxScroll <= 0 || d.modal.depsModal.epoch != 2 {
		t.Fatal("posted result did not refresh the same owned window")
	}
}

func TestWinUIModalFirstSSHConnection(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	d.hwnd = v22CreateParent(t)
	defer d.closeModal()
	addr, port := srv.HostPort()
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: addr, port: itoa(port), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	sess := &sshSession{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0
	d.connectSSH(sess)
	if !drainUntil(t, d, func() bool { return d.modal.winuiWin != nil }, 5*time.Second) {
		t.Fatal("SSH inspection did not present a real fingerprint dialog")
	}
	snapshotOwnedModal(t, d)
	if d.modal.kind != modalHostKey || d.app.ssh.prompt.fingerprint != srv.Fingerprint() || srv.AuthAttempts() != 0 {
		t.Fatal("wrong fingerprint or authentication before explicit trust")
	}
	w := d.modal.winuiWin
	r := w.Snapshot().Bounds()
	buttons := hostKeyButtons(false, int32(r.Dx()), int32(r.Dy()), func(n int32) int32 { return (n*w.DPI() + 48) / 96 })
	if len(buttons) != 2 || buttons[1].cmd != hostKeyAccept {
		t.Fatal("first-use acceptance missing")
	}
	clickOwnedModal(t, d, buttons[1].rect)
	if d.modal.open || d.app.ssh.prompt.open || !isWindowEnabledTest(d.hwnd) {
		t.Fatal("accept did not restore owner")
	}
	if !drainUntil(t, d, func() bool { return sess.status == sshConnected }, 5*time.Second) {
		t.Fatalf("connect after click failed, status %v", sess.status)
	}
	d.disconnectSSH(sess)
}

func TestWinUIModalPendingSSHDoesNotDiscardDraft(t *testing.T) {
	d := detailModalWindow(t)
	defer d.closeModal()
	s := d.app.currentSession()
	s.explorer.hist = []explorerHistoryEntry{{sql: "select 1"}}
	if !d.openHistoryDetailModal(s, 0) {
		t.Fatal("open history")
	}
	h := snapshotOwnedModal(t, d)
	d.app.ssh.prompt = hostKeyPrompt{open: true, session: 25}
	d.presentHostKey()
	if d.app.ssh.prompt.open || d.modal.kind != modalHistoryDetail || snapshotOwnedModal(t, d) != h {
		t.Fatal("late SSH prompt displaced an independent modal")
	}
}

func TestWinUIModalLongSQLWrapProbeBound(t *testing.T) {
	sql := strings.Repeat("0123456789", 10000)
	lines := wrapTextByMeasure(sql, 80, true, func(s string) int32 {
		if len(s) > 160 {
			t.Fatalf("measured %d characters for an 80-column line", len(s))
		}
		return int32(len(s))
	})
	if len(lines) != 1250 || strings.Join(lines, "") != sql {
		t.Fatal("lost text while wrapping SQL")
	}
}
