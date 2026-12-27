package ssh

import (
	"context"
	"net"
	"opstool/internal/core"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTunnelTransportEOFReleasesPort(t *testing.T) {
	srv, tm, _, _ := sftpFixture(t)
	m := NewTunnelManager(nil, nil, func(ctx context.Context, id string) (*Conn, error) {
		return New(tm.trust).Dial(ctx, ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"})
	}, "")
	defer m.Close()
	spec := TunnelSpec{ID: "x", Name: "test", HostID: "h", Mode: TunnelLocal, LocalPort: freeLocalPort(t), RemoteHost: "localhost", RemotePort: 80}
	if err := m.Add(spec); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	addr := m.Status()[0].ListenAddr
	srv.CloseConns()
	until := time.Now().Add(4 * time.Second)
	for m.Status()[0].Status != TunnelError && time.Now().Before(until) {
		time.Sleep(10 * time.Millisecond)
	}
	if st := m.Status()[0]; st.Status != TunnelError || st.ListenAddr != "" {
		t.Fatal(st)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
}
func TestUploadCancelRemovesPartial(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sc, err := New(m.trust).OpenSFTP(ctx, ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()
	src := filepath.Join(t.TempDir(), "data")
	if err = os.WriteFile(src, make([]byte, 2<<20), 0600); err != nil {
		t.Fatal(err)
	}
	n, err := sc.Upload(ctx, src, "data", UploadOpts{}, func(p UploadProgress) {
		if p.Bytes > 0 {
			cancel()
		}
	})
	if err == nil || n <= 0 || n >= 2<<20 {
		t.Fatal(n, err)
	}
	if files, e := os.ReadDir(root); e != nil || len(files) != 0 {
		t.Fatal(files, e)
	}
}

func TestUploadDisconnectReportsUnconfirmedTemp(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	ctx := context.Background()
	sc, err := New(m.trust).OpenSFTP(ctx, ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()
	src := filepath.Join(t.TempDir(), "data")
	if err = os.WriteFile(src, make([]byte, 2<<20), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = sc.Upload(ctx, src, "data", UploadOpts{}, func(p UploadProgress) {
		if p.Bytes > 0 {
			srv.CloseConns()
		}
	})
	if err == nil || !strings.Contains(err.Error(), "清理未确认") {
		t.Fatal(err)
	}
	files, e := os.ReadDir(root)
	if e != nil || len(files) != 1 || !strings.Contains(err.Error(), files[0].Name()) || files[0].Name() == "data" {
		t.Fatal(files, e, err)
	}
}

func TestInterruptedDownloadRetainsUnverifiedFile(t *testing.T) {
	name := filepath.Join(t.TempDir(), "interrupted.part")
	if err := os.WriteFile(name, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	rec := storedTaskV1{Phase: "downloading", TempPath: name, Attempts: []storedAttempt{{TransferID: "attempt"}}}
	m := &TransferManager{}
	if err := m.determineCommitOutcome(&rec); err != nil {
		t.Fatal(err)
	}
	a := rec.Attempts[0]
	data, err := os.ReadFile(name)
	if err != nil || string(data) != "foreign" || rec.State != TaskFailed || a.State != TaskFailed || a.FinishedAt.IsZero() || !strings.Contains(a.ErrMessage, "interrupted.part") {
		t.Fatal(a, err)
	}
}
