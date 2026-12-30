package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestG22SSHButtonsHandleEnterOnPaintedFocus(t *testing.T) {
	d := makeAnchorWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.paintHover = &d.windowHover
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "test-ssh", name: "Test SSH", host: "127.0.0.1", port: "22", env: envTest}}
	d.newSSHSession("test-ssh")
	session := d.app.ssh.activeSession()
	frame := wapi.RECT{Right: 760, Bottom: 620}
	focus := func(kind string) {
		t.Helper()
		d.paintFrame(0, frame, false)
		for i := 0; i < d.hits.focusCount(); i++ {
			hit, _ := d.hits.focusRect(i)
			if hit.action.kind == kind {
				d.focusIndex = i
				return
			}
		}
		t.Fatalf("painted focus is missing %s", kind)
	}

	focus("ssh-toggle")
	if !d.onKeyDown(vkReturn) || !d.app.ssh.prompt.open || session.status != sshAwaitTrust {
		t.Fatal("Enter did not open host key confirmation")
	}
	if d.onKeyDown(vkReturn) || !d.app.ssh.prompt.open || session.status != sshAwaitTrust {
		t.Fatal("background SSH action ran while host key confirmation was open")
	}
	d.rejectHostKey()
	session.status = sshConnected

	focus("sftp-toggle")
	if !d.onKeyDown(vkReturn) || !session.sftpOpen {
		t.Fatal("Enter did not open the SFTP drawer")
	}
	focus("sftp-toggle")
	if !d.onKeyDown(vkReturn) || session.sftpOpen {
		t.Fatal("Enter did not close the SFTP drawer")
	}

	focus("ssh-toggle")
	if !d.onKeyDown(vkReturn) || session.status != sshDisconnected {
		t.Fatal("Enter did not disconnect the SSH session")
	}
}
