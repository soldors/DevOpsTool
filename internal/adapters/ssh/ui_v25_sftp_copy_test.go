package ssh

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

type day25ShortWriter struct{}

func (day25ShortWriter) Write(p []byte) (int, error) {
	return len(p) - 1, nil
}

func TestSFTPCopyRejectsShortWrites(t *testing.T) {
	const payload = "test payload"
	progress := false
	written, err := copyWithProgress(context.Background(), day25ShortWriter{}, strings.NewReader(payload),
		int64(len(payload)), func(int64) { progress = true })
	if !core.IsKind(err, core.ErrStorage) || !errors.Is(err, io.ErrShortWrite) ||
		written != int64(len(payload)-1) || progress {
		t.Fatalf("written=%d progress=%v err=%v", written, progress, err)
	}
}

func TestSFTPDownloadPrematureEOFPreservesDestination(t *testing.T) {
	server, manager, events, root := sftpFixture(t)
	const remoteName = "remote.log"
	remote := filepath.Join(root, remoteName)
	dir := t.TempDir()
	destination := filepath.Join(dir, "destination.log")
	content := bytes.Repeat([]byte("remote payload\n"), 180000)
	original := []byte("existing destination bytes")
	if err := os.WriteFile(remote, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, original, 0o600); err != nil {
		t.Fatal(err)
	}
	terminal := make(chan core.Event, 4)
	t.Cleanup(events.Subscribe(func(event core.Event) {
		if event.Kind == core.EventSFTP && (event.State == "failed" || event.State == "succeeded" || event.State == "canceled") {
			terminal <- event
		}
	}))
	waitTerminal := func(id core.TransferID) core.Event {
		t.Helper()
		select {
		case event := <-terminal:
			if event.ID != string(id) {
				t.Fatalf("terminal event belongs to %s, want %s", event.ID, id)
			}
			return event
		case <-time.After(5 * time.Second):
			t.Fatalf("did not receive terminal event for %s", id)
		}
		return core.Event{}
	}
	checkDestination := func(want []byte) {
		t.Helper()
		got, err := os.ReadFile(destination)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("destination size=%d want=%d err=%v", len(got), len(want), err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(destination) {
			t.Fatalf("unexpected destination directory: %v err=%v", entries, err)
		}
	}

	target := ftpTarget(server)
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	cut := make(chan error, 1)
	var truncateOnce sync.Once
	id, err := manager.Download(context.Background(), target, secrets, remoteName, destination, func(progress TransferProgress) {
		truncateOnce.Do(func() { cut <- os.Truncate(remote, progress.Bytes) })
	})
	if err != nil {
		t.Fatal(err)
	}
	event := waitTerminal(id)
	select {
	case err := <-cut:
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("transfer never reached the truncate step")
	}
	if event.State != "failed" || !errors.Is(event.Err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated transfer terminal: %+v", event)
	}
	checkDestination(original)

	if err := os.WriteFile(remote, content, 0o600); err != nil {
		t.Fatal(err)
	}
	retry, err := manager.Download(context.Background(), target, secrets, remoteName, destination, nil)
	if err != nil {
		t.Fatal(err)
	}
	if event := waitTerminal(retry); event.State != "succeeded" {
		t.Fatalf("retry terminal: %+v", event)
	}
	checkDestination(content)
}
