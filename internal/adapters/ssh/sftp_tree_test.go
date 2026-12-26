package ssh

import (
	"context"
	"opstool/internal/core"
	"os"
	"path/filepath"
	"testing"
)

func TestSFTPTreeRoundTrip(t *testing.T) {
	srv, m, _, _ := sftpFixture(t)
	ctx := context.Background()
	sc, e := New(m.trust).OpenSFTP(ctx, ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"})
	if e != nil {
		t.Fatal(e)
	}
	defer sc.Close()
	local := filepath.Join(t.TempDir(), "tree")
	if e = os.MkdirAll(filepath.Join(local, "empty"), 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(local, "data"), []byte("content"), 0600); e != nil {
		t.Fatal(e)
	}
	if p, e := sc.TransferTree(ctx, ".", "", []string{local}, true, nil); e != nil || p.Done != 3 {
		t.Fatalf("upload %+v %v", p, e)
	}
	dest := t.TempDir()
	for i := 0; i < 2; i++ {
		p, e := sc.TransferTree(ctx, ".", dest, []string{"tree"}, false, nil)
		if e != nil || p.Skipped != i || p.Done != 3-i {
			t.Fatalf("download %+v %v", p, e)
		}
	}
	if b, e := os.ReadFile(filepath.Join(dest, "tree", "data")); e != nil || string(b) != "content" {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(dest, "tree", "empty")); e != nil {
		t.Fatal(e)
	}
	stop, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = sc.TransferTree(stop, ".", dest, []string{"tree"}, false, nil); e == nil {
		t.Fatal("ignored cancellation")
	}
}
