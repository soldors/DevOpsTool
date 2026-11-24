package export

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestDay27C5AlreadyCanceledSyncAndAsync(t *testing.T) {
	for _, syncEntry := range []bool{false, true} {
		name := "async"
		if syncEntry {
			name = "sync"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "out.csv")
			before := c5WriteOldTarget(t, path)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			svc, events := c9NewService()
			req := Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "值"}), IncludeHeader: true}
			var id core.TransferID
			var err error
			if syncEntry {
				_, err = svc.StartSync(ctx, req)
			} else {
				id, err = svc.Start(ctx, req)
				if err != nil {
					t.Fatal(err)
				}
			}
			svc.Close()
			if syncEntry {
				if err == nil || !core.IsKind(err, core.ErrCanceled) {
					t.Fatalf("entry error = %v, want canceled", err)
				}
			} else if err != nil {
				t.Fatalf("async Start returned error: %v", err)
			}
			if !syncEntry {
				if ev := c9Terminal(t, events, id); ev.State != "canceled" || !core.IsKind(ev.Err, core.ErrCanceled) {
					t.Fatalf("terminal = %+v", ev)
				}
			} else {
				ev := c9Terminal(t, events, c2OnlyTerminalID(t, events))
				if ev.State != "canceled" || !core.IsKind(ev.Err, core.ErrCanceled) {
					t.Fatalf("terminal = %+v", ev)
				}
			}
			c5AssertOldTarget(t, path, before)
			c5AssertNoPart(t, dir)
			c9AssertSingleTerminals(t, events)
		})
	}
}

func TestDay27C5DeadlineDuringWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	before := c5WriteOldTarget(t, path)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	svc, events := c9NewService()
	svc.progressEvery = 1
	started := make(chan struct{})
	events.dispatcher.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventExport && ev.State == "running" {
			if progress, ok := ev.Payload.(*Progress); ok && progress.RowsWritten == 1 {
				close(started)
				<-ctx.Done()
			}
		}
	})
	id, err := svc.Start(ctx, Request{TargetPath: path, Snapshot: c9LargeSnapshot(1000), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, started, "write progress")
	ev := c9WaitTerminal(t, events, id)
	if ev.State != "failed" || !core.IsKind(ev.Err, core.ErrTimeout) {
		t.Fatalf("deadline terminal = %+v", ev)
	}
	svc.Close()
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
}

func TestDay27C5AsyncCancelAroundSyncAndRetry(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cancelAt  string
		wantStage []string
	}{
		{name: "after_flush", cancelAt: "flush", wantStage: []string{"flush", "close"}},
		{name: "after_sync", cancelAt: "sync", wantStage: []string{"flush", "sync", "close"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "out.csv")
			before := c5WriteOldTarget(t, path)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			svc, events := c9NewService()
			stages := []string{}
			c2InstallHooks(svc, &stages, "", cancel, tc.cancelAt)
			id, err := svc.Start(ctx, Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "值"}), IncludeHeader: true})
			if err != nil {
				t.Fatal(err)
			}
			ev := c9WaitTerminal(t, events, id)
			if ev.State != "canceled" || !core.IsKind(ev.Err, core.ErrCanceled) {
				t.Fatalf("terminal = %+v", ev)
			}
			if !reflect.DeepEqual(stages, tc.wantStage) {
				t.Fatalf("stages = %v, want %v", stages, tc.wantStage)
			}
			c5AssertOldTarget(t, path, before)
			c5AssertNoPart(t, dir)

			c2ResetHooks(svc)
			retryID, err := svc.Start(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"retry"}}, core.Column{Name: "值"}), IncludeHeader: true})
			if err != nil {
				t.Fatal(err)
			}
			if ev := c9WaitTerminal(t, events, retryID); ev.State != "succeeded" {
				t.Fatalf("retry terminal = %+v", ev)
			}
			svc.Close()
			c5AssertNoPart(t, dir)
			c9AssertSingleTerminals(t, events)
		})
	}
}

func TestDay27C5CancelEnteringReplaceCommits(t *testing.T) {
	for _, syncEntry := range []bool{false, true} {
		name := "async"
		if syncEntry {
			name = "sync"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "out.csv")
			before := c5WriteOldTarget(t, path)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			svc, events := c9NewService()
			entered := make(chan struct{})
			release := make(chan struct{})
			var releaseOnce sync.Once
			releaseCommit := func() { releaseOnce.Do(func() { close(release) }) }
			defer releaseCommit()
			svc.replaceFile = func(from, to string) error {
				close(entered)
				<-release
				return os.Rename(from, to)
			}
			req := Request{TargetPath: path, Snapshot: snap([][]string{{"committed"}}, core.Column{Name: "值"}), IncludeHeader: true}
			var id core.TransferID
			var err error
			if syncEntry {
				result := make(chan error, 1)
				go func() {
					_, runErr := svc.StartSync(ctx, req)
					result <- runErr
				}()
				c9WaitSignal(t, entered, "replace entry")
				cancel()
				releaseCommit()
				if runErr := <-result; runErr != nil {
					t.Fatalf("sync commit returned error: %v", runErr)
				}
			} else {
				id, err = svc.Start(ctx, req)
				if err != nil {
					t.Fatal(err)
				}
				c9WaitSignal(t, entered, "replace entry")
				svc.Cancel(id)
				releaseCommit()
			}
			svc.Close()
			terminalID := id
			if syncEntry {
				terminalID = c2OnlyTerminalID(t, events)
			}
			ev := c9Terminal(t, events, terminalID)
			if ev.State != "succeeded" {
				t.Fatalf("commit-stage terminal = %+v", ev)
			}
			outcome := c9Outcome(t, ev)
			if outcome.TransferID != terminalID || !bytes.Contains(c9ReadFile(t, path), []byte("committed")) {
				t.Fatalf("commit ownership/content = %+v", outcome)
			}
			if bytes.Equal(c9ReadFile(t, path), before) {
				t.Fatal("committed target retained old bytes")
			}
			c5AssertNoPart(t, dir)
			c9AssertSingleTerminals(t, events)
		})
	}
}

func TestDay27C5CloseWaitsForActiveTask(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	before := c5WriteOldTarget(t, path)
	svc, events := c9NewService()
	svc.progressEvery = 1
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseProgress := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseProgress()
	events.dispatcher.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventExport && ev.State == "running" {
			if progress, ok := ev.Payload.(*Progress); ok && progress.RowsWritten == 1 {
				close(started)
				<-release
			}
		}
	})
	id, err := svc.Start(context.Background(), Request{TargetPath: path, Snapshot: c9LargeSnapshot(1000), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, started, "write progress")
	closed := make(chan struct{})
	go func() {
		svc.Close()
		close(closed)
	}()
	c9WaitClosed(t, svc)
	releaseProgress()
	c9WaitSignal(t, closed, "service close")
	ev := c9Terminal(t, events, id)
	if ev.State != "canceled" || !core.IsKind(ev.Err, core.ErrCanceled) {
		t.Fatalf("close terminal = %+v", ev)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
}
