package ssh

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestG22SFTPDisconnectAfterBytesWrittenAndRetry(t *testing.T) {
	srv, manager, events, root := sftpFixture(t)
	const remote = "断连.log"
	content := []byte(strings.Repeat("SFTP 回环内容\n", 80000))
	if err := os.WriteFile(filepath.Join(root, remote), content, 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	local := filepath.Join(dir, remote)
	original := []byte("original local file")
	if err := os.WriteFile(local, original, 0o600); err != nil {
		t.Fatal(err)
	}

	terminal := make(chan core.Event, 4)
	t.Cleanup(events.Subscribe(func(ev core.Event) {
		switch ev.State {
		case "failed", "succeeded", "canceled":
			terminal <- ev
		}
	}))
	waitTerminal := func(wantID core.TransferID) core.Event {
		t.Helper()
		select {
		case ev := <-terminal:
			if ev.Kind != core.EventSFTP || ev.ID != string(wantID) {
				t.Fatalf("unexpected transfer terminal: %+v", ev)
			}
			return ev
		case <-time.After(10 * time.Second):
			t.Fatalf("no terminal event for %s", wantID)
		}
		return core.Event{}
	}
	checkFile := func(want []byte) {
		t.Helper()
		got, err := os.ReadFile(local)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("destination bytes = %d, want %d, err=%v", len(got), len(want), err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 || entries[0].Name() != remote {
			t.Fatalf("unexpected destination directory contents: %v, err=%v", entries, err)
		}
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	target := ftpTarget(srv)
	cut := make(chan TransferProgress, 1)
	var once sync.Once
	first, err := manager.Download(context.Background(), target, secrets, remote, local, func(progress TransferProgress) {
		once.Do(func() {
			srv.CloseConns()
			cut <- progress
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	ev := waitTerminal(first)
	if ev.State != "failed" || !core.IsKind(ev.Err, core.ErrAddress) {
		t.Fatalf("disconnect terminal = %+v", ev)
	}
	select {
	case progress := <-cut:
		if progress.TransferID != first || progress.Bytes <= 0 || progress.Bytes >= int64(len(content)) {
			t.Fatalf("connection closed outside of an active transfer: %+v", progress)
		}
		t.Logf("connection closed after %d of %d bytes", progress.Bytes, len(content))
	default:
		t.Fatal("no write progress before disconnect")
	}
	checkFile(original)

	second, err := manager.Download(context.Background(), target, secrets, remote, local, nil)
	if err != nil || second == first {
		t.Fatalf("retry id=%s first=%s err=%v", second, first, err)
	}
	if ev := waitTerminal(second); ev.State != "succeeded" {
		t.Fatalf("retry terminal = %+v", ev)
	}
	checkFile(content)
}
