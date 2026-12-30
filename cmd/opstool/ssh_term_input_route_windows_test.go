package main

import (
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/fxtest"
)

func TestSSHConnectedTerminalRoutesNativeInputAndBlinks(t *testing.T) {
	server := fxtest.NewSSHServer(t, "ops", "secret")
	t.Cleanup(server.Close)
	d, live, _ := newSSHLiveWindow(t, server)
	t.Cleanup(live.close)
	t.Cleanup(d.stopSSHCursorBlink)
	d.hwnd, d.ready = 0, true
	d.app.module = moduleSSH
	nightResetSSH(d)

	previous := nativeUI
	nativeUI = d
	t.Cleanup(func() { nativeUI = previous })
	fxtest.ConfirmServer(t, live.trust, server)
	host, port := server.HostPort()
	d.app.ssh.hosts = []sshHost{{
		id: "terminal", name: "terminal", host: host, port: itoa(port),
		user: "ops", credRef: "cred://ssh/test", env: envTest, live: true,
	}}
	d.sshOpenHostSession("terminal")
	sess := d.app.ssh.activeSession()
	if !drainUntil(t, d, func() bool { return sess.status == sshConnected }, 5*time.Second) {
		t.Fatalf("loopback SSH did not connect: %v", sess.status)
	}
	if !d.sshTermFocused() || !d.sshCursorVisibleNow() {
		t.Fatal("a connected active session must immediately take terminal input and show the caret")
	}

	nativeWindowProc(d.hwnd, wapi.WM_CHAR, 'Z', 0)
	nativeWindowProc(d.hwnd, wapi.WM_CHAR, '中', 0)
	if !d.beginInputComposition() || !d.applyIMECommit("文") {
		t.Fatal("IME input was not routed to the connected terminal")
	}
	if !drainUntil(t, d, func() bool {
		var echo strings.Builder
		for _, line := range sess.lines {
			echo.WriteString(line.value)
		}
		return strings.Contains(echo.String(), "Z") && strings.Contains(echo.String(), "中") && strings.Contains(echo.String(), "文")
	}, 3*time.Second) {
		t.Fatalf("loopback PTY did not echo the native and IME input: %v", sess.lines)
	}

	if !drainUntil(t, d, func() bool { return !d.sshCursorVisibleNow() }, 2*time.Second) ||
		!drainUntil(t, d, d.sshCursorVisibleNow, 2*time.Second) {
		t.Fatal("caret did not alternate between hidden and visible")
	}
	d.sshTermBlurViewport()
	if d.sshCursorTimer != nil || d.sshCursorShouldShow() {
		t.Fatal("caret timer must stop when the terminal leaves focus")
	}
}

func TestSSHNativeTerminalSpecialKeysAreSentOnce(t *testing.T) {
	d := xshellWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	d.ready = true
	if !d.sshTermFocusViewport(sess) {
		t.Fatal("cannot focus the terminal")
	}
	t.Cleanup(d.stopSSHCursorBlink)

	var writes []byte
	previousHook := sshTestWriteHook
	sshTestWriteHook = func(data []byte) bool { writes = append(writes, data...); return true }
	t.Cleanup(func() { sshTestWriteHook = previousHook })
	previousUI := nativeUI
	nativeUI = d
	t.Cleanup(func() { nativeUI = previousUI })
	for _, key := range []uintptr{vkReturn, vkBack, vkTabKey, vkUp} {
		nativeWindowProc(d.hwnd, wapi.WM_KEYDOWN, key, 0)
		if key != vkUp {
			nativeWindowProc(d.hwnd, wapi.WM_CHAR, key, 0)
		}
	}
	for _, char := range []uintptr{0xd83d, 0xde42} {
		nativeWindowProc(d.hwnd, wapi.WM_CHAR, char, 0)
	}
	if got, want := string(writes), "\r\x7f\t\x1b[A🙂"; got != want {
		t.Fatalf("PTY received %q, want %q", got, want)
	}
}
