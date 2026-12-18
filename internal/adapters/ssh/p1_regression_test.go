package ssh

import (
	"context"
	"crypto/sha256"
	"errors"
	"net"
	"opstool/internal/core"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestP1RegressionUpload(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	ctx := context.Background()
	sc, err := New(m.trust).OpenSFTP(ctx, ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()
	target := filepath.Join(root, "conf.txt")
	local := filepath.Join(t.TempDir(), "conf.txt")
	if err = os.WriteFile(target, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	old, stamp, mode, err := sc.ReadSmallFile(ctx, "conf.txt", 1024)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(target, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(target, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if err = sc.WriteSmallFile(ctx, "conf.txt", []byte("editor"), mode, stamp, false, sha256.Sum256(old)); !errors.Is(err, ErrSFTPConflict) {
		t.Fatalf("same timestamp conflict: %v", err)
	}
	if err = os.WriteFile(local, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = sc.Upload(ctx, local, "conf.txt", UploadOpts{}, nil)
	if !IsUploadTargetExists(err) {
		t.Fatalf("expected conflict: %v", err)
	}
	if data, _ := os.ReadFile(target); string(data) != "external" {
		t.Fatalf("replaced without overwrite option, contents=%q err=%v", data, err)
	}
}
func TestP1RegressionChallenge(t *testing.T) {
	r, _ := keyboardInteractive("demo", nil)("", "", []string{"PIN:"}, []bool{false})
	if len(r) > 0 && r[0] == "demo" {
		t.Fatal("account password used for PIN")
	}
}
func TestP1RegressionEphemeralClose(t *testing.T) {
	m := NewTunnelManager(nil, nil, func(context.Context, string) (*Conn, error) { return &Conn{}, nil }, "")
	port, err := m.EnsureEphemeralLocal(context.Background(), "jump", "target", 1234)
	if err != nil {
		t.Fatal(err)
	}
	defer m.ReleaseEphemeralLocal("jump", "target", 1234)
	m.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("listener still bound after Close: %v", err)
	}
	ln.Close()
}
func TestP1RegressionStopStarting(t *testing.T) {
	ready, resume := make(chan struct{}), make(chan struct{})
	m := NewTunnelManager(nil, nil, func(context.Context, string) (*Conn, error) { close(ready); <-resume; return &Conn{}, nil }, "")
	defer m.Close()
	if err := m.Add(TunnelSpec{ID: "x", Name: "test", HostID: "test", Mode: TunnelLocal, LocalPort: freeLocalPort(t), RemoteHost: "127.0.0.1", RemotePort: 1234}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- m.Start(context.Background(), "x") }()
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("start failed")
	}
	m.Stop("x")
	close(resume)
	<-done
	if m.Status()[0].Status == TunnelRunning {
		t.Fatal("running after Stop")
	}
}
