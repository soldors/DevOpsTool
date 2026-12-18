package main

import (
	"opstool/internal/adapters/ssh"
	"runtime"
	"testing"
)

func TestP1RegressionJumpSave(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "bastion", name: "bastion"}}
	d.app.ssh.hostForm = sshHostForm{name: "review", host: "test.invalid", port: "22", user: "test", jumpHostID: "bastion", authMode: sshAuthAgent}
	d.sshFormConnect()
	h := d.sshHostByID("review")
	if h == nil {
		t.Fatal("not created")
	}
	if h.JumpHostID != "bastion" {
		t.Fatalf("saved jumpHostID=%q", h.JumpHostID)
	}
}

func TestP1RouteRoundTrip(t *testing.T) {
	a := newAppState()
	a.api.sshRoute = "h1"
	req := a.api.snapshotAPIRequest().request()
	spec := apiSpecFromConfig(req)
	if apiConfigFromSpec("collection", spec).SSHHostID != "h1" {
		t.Fatal("API route lost")
	}
	c := connDialogState{driver: "PostgreSQL", name: "db", host: "db.test", port: "5432", db: "db", username: "user", password: "test", sshRoute: "h1"}
	rec, _, err := c.connectionInput()
	if err != nil || rec.Target().SSHTunnelHostID != "h1" {
		t.Fatalf("SQL route lost: %v", err)
	}
}
func TestP1NativeTunnelForm(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := sshP0HostWindow(t)
	initial := ssh.TunnelSpec{ID: "id", Name: "test", HostID: "h1", Mode: ssh.TunnelRemote, LocalHost: "db.test", LocalPort: 1234, RemoteHost: "127.0.0.1", RemotePort: 5678, AutoStart: true}
	var got ssh.TunnelSpec
	d.editTunnelForm(initial, func(spec ssh.TunnelSpec) error { got = spec; return nil })
	defer d.closeModal()
	v, ok := tunnelFormStates.Load(d.modal.hwnd)
	if !ok {
		t.Fatal("form missing")
	}
	s := v.(*tunnelFormState)
	if len(s.edits) != 5 {
		t.Fatal("native inputs missing")
	}
	d.tunnelFormSave(s)
	if got != initial || d.modal.open || !s.disposed {
		t.Fatalf("save: %+v, %s", got, s.err)
	}
}
