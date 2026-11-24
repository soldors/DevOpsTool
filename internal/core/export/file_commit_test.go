package export

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestC5CancelBeforeCommitPreservesTarget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	before := c5WriteOldTarget(t, path)
	s := snap([][]string{{"a"}, {"b"}, {"c"}}, core.Column{Name: "c"})
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 2)
	ctx, cancel := context.WithCancel(context.Background())
	var once sync.Once
	events.Subscribe(func(ev core.Event) {
		if ev.Kind != core.EventExport {
			return
		}
		if progress, ok := ev.Payload.(*Progress); ok && progress.RowsWritten == 3 {
			once.Do(cancel)
		}
		if isTerminalExport(ev.State) {
			terminal <- ev
		}
	})
	svc := NewService(events)
	svc.progressEvery = 1
	id, err := svc.Start(ctx, Request{TargetPath: path, Snapshot: s, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	ev := waitC5Event(t, terminal, id)
	if ev.State != "canceled" || !core.IsKind(ev.Err, core.ErrCanceled) {
		t.Fatalf("terminal = %+v", ev)
	}
	svc.Close()
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c5AssertSingleTerminal(t, terminal)
}

func TestC5CancelAfterCommitKeepsSuccess(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	before := c5WriteOldTarget(t, path)
	s := snap([][]string{{"new"}}, core.Column{Name: "c"})
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 2)
	committed := make(chan struct{})
	svc := NewService(events)
	svc.replaceFile = func(from, to string) error {
		if err := os.Rename(from, to); err != nil {
			return err
		}
		close(committed)
		return nil
	}
	events.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventExport && isTerminalExport(ev.State) {
			terminal <- ev
		}
	})
	id, err := svc.Start(context.Background(), Request{TargetPath: path, Snapshot: s, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c5WaitSignal(t, committed, "commit")
	svc.Cancel(id)
	ev := waitC5Event(t, terminal, id)
	if ev.State != "succeeded" {
		t.Fatalf("cancel after commit changed terminal: %+v", ev)
	}
	svc.Close()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(after) == sha256.Sum256(before) || !strings.Contains(string(after), "new") {
		t.Fatalf("committed target not replaced: %q", after)
	}
	c5AssertNoPart(t, dir)
	c5AssertSingleTerminal(t, terminal)
}

func TestC5CancelDuringCommitCommitWins(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	before := c5WriteOldTarget(t, path)
	s := snap([][]string{{"new"}}, core.Column{Name: "c"})
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 2)
	entered := make(chan struct{})
	release := make(chan struct{})
	svc := NewService(events)
	svc.replaceFile = func(from, to string) error {
		close(entered)
		<-release
		return os.Rename(from, to)
	}
	events.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventExport && isTerminalExport(ev.State) {
			terminal <- ev
		}
	})
	id, err := svc.Start(context.Background(), Request{TargetPath: path, Snapshot: s, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c5WaitSignal(t, entered, "commit entry")
	svc.Cancel(id)
	close(release)
	ev := waitC5Event(t, terminal, id)
	if ev.State != "succeeded" {
		t.Fatalf("cancel during commit should allow commit to win: %+v", ev)
	}
	svc.Close()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(after) == sha256.Sum256(before) || !strings.Contains(string(after), "new") {
		t.Fatalf("commit did not replace target: %q", after)
	}
	c5AssertNoPart(t, dir)
	c5AssertSingleTerminal(t, terminal)
}

func TestC5TimeoutPreservesTarget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	before := c5WriteOldTarget(t, path)
	s := snap([][]string{{"new"}}, core.Column{Name: "c"})
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 2)
	events.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventExport && isTerminalExport(ev.State) {
			terminal <- ev
		}
	})
	svc := NewService(events)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	id, err := svc.Start(ctx, Request{TargetPath: path, Snapshot: s, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	ev := waitC5Event(t, terminal, id)
	if ev.State != "failed" || !core.IsKind(ev.Err, core.ErrTimeout) {
		t.Fatalf("timeout terminal = %+v", ev)
	}
	svc.Close()
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c5AssertSingleTerminal(t, terminal)
}

func TestC5RenameFailureAndImmediateRetry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	before := c5WriteOldTarget(t, path)
	s := snap([][]string{{"new"}}, core.Column{Name: "c"})
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 4)
	events.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventExport && isTerminalExport(ev.State) {
			terminal <- ev
		}
	})
	svc := NewService(events)
	var mu sync.Mutex
	attempts := 0
	svc.replaceFile = func(from, to string) error {
		mu.Lock()
		attempts++
		first := attempts == 1
		mu.Unlock()
		if first {
			return errors.New("inject: rename denied")
		}
		return os.Rename(from, to)
	}
	if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: s, IncludeHeader: true}); err == nil {
		t.Fatal("first rename should fail")
	}
	failed := waitC5AnyEvent(t, terminal)
	if failed.State != "failed" || !core.IsKind(failed.Err, core.ErrStorage) {
		t.Fatalf("rename failure terminal = %+v", failed)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)

	id, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: s, IncludeHeader: true})
	if err != nil {
		t.Fatalf("immediate retry failed: %v", err)
	}
	succeeded := waitC5Event(t, terminal, id)
	if succeeded.State != "succeeded" {
		t.Fatalf("retry terminal = %+v", succeeded)
	}
	svc.Close()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(after) == sha256.Sum256(before) || !strings.Contains(string(after), "new") {
		t.Fatalf("retry did not replace target: %q", after)
	}
	c5AssertNoPart(t, dir)
	c5AssertSingleTerminal(t, terminal)
	mu.Lock()
	gotAttempts := attempts
	mu.Unlock()
	if gotAttempts != 2 {
		t.Fatalf("rename attempts = %d, want 2", gotAttempts)
	}
}

func TestC5SuccessOverwriteWindowsEvidence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	before := c5WriteOldTarget(t, path)
	s := snap([][]string{{"新内容", "2"}}, core.Column{Name: "名称"}, core.Column{Name: "数值"})
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 2)
	events.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventExport && isTerminalExport(ev.State) {
			terminal <- ev
		}
	})
	svc := NewService(events)
	id, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: s, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	ev := waitC5Event(t, terminal, id)
	if ev.State != "succeeded" {
		t.Fatalf("overwrite terminal = %+v", ev)
	}
	svc.Close()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(after) == sha256.Sum256(before) {
		t.Fatal("successful overwrite left old bytes")
	}
	outcome := ev.Payload.(*Outcome)
	if outcome.RowsWritten != 1 || outcome.Bytes != int64(len(after)) {
		t.Fatalf("outcome = %+v, file bytes = %d", outcome, len(after))
	}
	c5AssertNoPart(t, dir)
	c5AssertSingleTerminal(t, terminal)

	if evidenceDir := os.Getenv("OPSTOOL_C5_EVIDENCE_DIR"); evidenceDir != "" {
		if err := os.MkdirAll(evidenceDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(evidenceDir, "windows-overwrite-before.bin"), before, 0o600); err != nil {
			t.Fatal(err)
		}
		encoded := base64.StdEncoding.EncodeToString(after)
		if err := os.WriteFile(filepath.Join(evidenceDir, "windows-overwrite-after.csv.b64"), []byte(encoded+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		summary := fmt.Sprintf("before_sha256=%x\nafter_sha256=%x\nrows=%d\nbytes=%d\n", sha256.Sum256(before), sha256.Sum256(after), outcome.RowsWritten, outcome.Bytes)
		if err := os.WriteFile(filepath.Join(evidenceDir, "windows-overwrite.txt"), []byte(summary), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func c5WriteOldTarget(t *testing.T, path string) []byte {
	t.Helper()
	before := []byte("old-target-bytes")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	return before
}

func c5AssertOldTarget(t *testing.T, path string, before []byte) {
	t.Helper()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(after) != sha256.Sum256(before) {
		t.Fatalf("old target changed: before=%x after=%x", sha256.Sum256(before), sha256.Sum256(after))
	}
}

func c5AssertNoPart(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".part") {
			t.Fatalf("temporary file left: %s", entry.Name())
		}
	}
}

func c5AssertSingleTerminal(t *testing.T, terminal <-chan core.Event) {
	t.Helper()
	select {
	case ev := <-terminal:
		t.Fatalf("duplicate terminal event: %+v", ev)
	default:
	}
}

func c5WaitSignal(t *testing.T, signal <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", name)
	}
}

func waitC5Event(t *testing.T, events <-chan core.Event, id core.TransferID) core.Event {
	t.Helper()
	ev := waitC5AnyEvent(t, events)
	if ev.ID != string(id) {
		t.Fatalf("event ID = %q, want %q", ev.ID, id)
	}
	return ev
}

func waitC5AnyEvent(t *testing.T, events <-chan core.Event) core.Event {
	t.Helper()
	select {
	case ev := <-events:
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for export terminal event")
		return core.Event{}
	}
}
