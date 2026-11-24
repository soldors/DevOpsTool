package ssh

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestG21DownloadProtectsTargetCreatedAfterTransferStarts(t *testing.T) {
	server, manager, events, root := sftpFixture(t)
	const remote = "remote.log"
	if err := os.WriteFile(filepath.Join(root, remote), []byte("remote bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), remote)

	var mu sync.Mutex
	var received []core.Event
	events.Subscribe(func(event core.Event) {
		mu.Lock()
		defer mu.Unlock()
		received = append(received, event)
	})
	// The destination becomes occupied only after the transfer has written its first bytes.
	const competing = "created by a different writer"
	var once sync.Once
	created := make(chan error, 1)
	id, err := manager.DownloadOpts(context.Background(), ftpTarget(server),
		core.Secrets{"username": "ops", "password": "pw-secret"}, remote, target, DownloadOptions{},
		func(TransferProgress) {
			once.Do(func() { created <- os.WriteFile(target, []byte(competing), 0o600) })
		})
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitTerminal71(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), received...)
	}, string(id), 5*time.Second)
	select {
	case err := <-created:
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("transfer did not reach the competing write")
	}
	if terminal.State != "failed" || !core.IsKind(terminal.Err, core.ErrState) {
		t.Fatalf("unexpected terminal event: %+v", terminal)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != competing {
		t.Fatalf("competing file was not preserved: %q err=%v", data, err)
	}
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected destination directory entries: %v err=%v", entries, err)
	}
}
