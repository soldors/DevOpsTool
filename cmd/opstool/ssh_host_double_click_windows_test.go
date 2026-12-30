package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestSSHHostRowDoubleClickOpensSession(t *testing.T) {
	d := xshellWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.ready = true
	previous := nativeUI
	nativeUI = d
	t.Cleanup(func() { nativeUI = previous })

	hostPoint := func(kind string) uintptr {
		t.Helper()
		d.hits.reset()
		d.paintSSH(0, v5WorkArea(1200, 800))
		for _, hit := range d.hits.regions {
			if hit.action.kind == kind && hit.action.a == "h1" {
				return packPoint16(wapi.POINT{
					X: hit.rect.Left + (hit.rect.Right-hit.rect.Left)/2,
					Y: hit.rect.Top + (hit.rect.Bottom-hit.rect.Top)/2,
				})
			}
		}
		t.Fatalf("host hit %s is missing", kind)
		return 0
	}
	click := func(point uintptr) {
		nativeWindowProc(d.hwnd, wapi.WM_LBUTTONDOWN, 0, point)
		nativeWindowProc(d.hwnd, wapi.WM_LBUTTONUP, 0, point)
	}
	doubleClick := func(point uintptr) {
		click(point)
		nativeWindowProc(d.hwnd, wapi.WM_LBUTTONDBLCLK, 0, point)
		nativeWindowProc(d.hwnd, wapi.WM_LBUTTONUP, 0, point)
	}

	point := hostPoint("ssh-host")
	click(point)
	if len(d.app.ssh.sessions) != 0 {
		t.Fatal("single click created an SSH session")
	}
	doubleClick(point)
	original := d.app.ssh.activeSession()
	if len(d.app.ssh.sessions) != 1 || original == nil || original.status != sshAwaitTrust {
		t.Fatalf("double click should open one session and start connecting, got %d sessions", len(d.app.ssh.sessions))
	}

	d.app.ssh.prompt = hostKeyPrompt{}
	original.status = sshConnected
	originalGeneration := original.gen
	d.newSSHSession("h1") // An offline tab for the same host must not shadow the connected tab.
	d.app.ssh.downloadsOpen = true
	doubleClick(hostPoint("ssh-host"))
	if len(d.app.ssh.sessions) != 2 || d.app.ssh.activeSession() != original || original.gen != originalGeneration {
		t.Fatal("double click should activate the connected session without creating a tab or reconnecting")
	}
	if d.app.ssh.downloadsOpen || d.app.ssh.termFocus != original.id {
		t.Fatal("double click should reveal and focus the existing terminal")
	}

	morePoint := hostPoint("ssh-host-more")
	hit, ok := d.hits.at(msgX(morePoint), msgY(morePoint))
	if !ok || hit.action.kind != "ssh-host-more" {
		t.Fatal("the host row must not cover the More menu button")
	}
}
