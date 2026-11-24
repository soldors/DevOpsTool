package export

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestDay27C2CommitOrderAndOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	before := c5WriteOldTarget(t, path)
	svc, events := c9NewService()
	stages := []string{}
	c2InstallHooks(svc, &stages, "", context.CancelFunc(nil), "")
	id, err := svc.StartSync(context.Background(), Request{
		TargetPath: path, Snapshot: snap([][]string{{"new"}, {"第二行"}}, core.Column{Name: "值"}), IncludeHeader: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Close()
	if want := []string{"flush", "sync", "close", "rename"}; !reflect.DeepEqual(stages, want) {
		t.Fatalf("commit stages = %v, want %v", stages, want)
	}
	ev := c9Terminal(t, events, id)
	if ev.State != "succeeded" {
		t.Fatalf("terminal = %+v", ev)
	}
	outcome := c9Outcome(t, ev)
	after := c9ReadFile(t, path)
	if bytes.Equal(after, before) || !bytes.Contains(after, []byte("第二行")) {
		t.Fatalf("successful overwrite did not replace target: %q", after)
	}
	if outcome.Bytes != int64(len(after)) || outcome.RowsWritten != 2 {
		t.Fatalf("outcome = %+v, file bytes = %d", outcome, len(after))
	}
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)

	if evidenceDir := os.Getenv("OPSTOOL_C2_EVIDENCE_DIR"); evidenceDir != "" {
		if err := os.MkdirAll(evidenceDir, 0o700); err != nil {
			t.Fatal(err)
		}
		summary := fmt.Sprintf("before_sha256=%x\nafter_sha256=%x\nrows=%d\nbytes=%d\nstages=%s\n",
			sha256.Sum256(before), sha256.Sum256(after), outcome.RowsWritten, outcome.Bytes, strings.Join(stages, ","))
		if err := os.WriteFile(filepath.Join(evidenceDir, "c2-success-summary.txt"), []byte(summary), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDay27C2StageFailuresPreserveTargetAndRetry(t *testing.T) {
	for _, stage := range []string{"flush", "sync", "close"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "out.csv")
			before := c5WriteOldTarget(t, path)
			svc, events := c9NewService()
			stages := []string{}
			c2InstallHooks(svc, &stages, stage, nil, "")
			_, err := svc.StartSync(context.Background(), Request{
				TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "值"}), IncludeHeader: true,
			})
			if err == nil || !core.IsKind(err, core.ErrStorage) {
				t.Fatalf("%s failure = %v, want storage error", stage, err)
			}
			failed := c9Terminal(t, events, c2OnlyTerminalID(t, events))
			if failed.State != "failed" || !core.IsKind(failed.Err, core.ErrStorage) {
				t.Fatalf("%s terminal = %+v", stage, failed)
			}
			c5AssertOldTarget(t, path, before)
			c5AssertNoPart(t, dir)
			wantStages := map[string][]string{
				"flush": {"flush", "close"},
				"sync":  {"flush", "sync", "close"},
				"close": {"flush", "sync", "close"},
			}[stage]
			if !reflect.DeepEqual(stages, wantStages) {
				t.Fatalf("%s failure stages = %v, want %v", stage, stages, wantStages)
			}

			c2ResetHooks(svc)
			retryID, err := svc.StartSync(context.Background(), Request{
				TargetPath: path, Snapshot: snap([][]string{{"retry"}}, core.Column{Name: "值"}), IncludeHeader: true,
			})
			if err != nil {
				t.Fatalf("immediate retry: %v", err)
			}
			if ev := c9Terminal(t, events, retryID); ev.State != "succeeded" {
				t.Fatalf("retry terminal = %+v", ev)
			}
			svc.Close()
			if after := c9ReadFile(t, path); bytes.Equal(after, before) || !bytes.Contains(after, []byte("retry")) {
				t.Fatalf("retry did not replace target: %q", after)
			}
			c5AssertNoPart(t, dir)
			c9AssertSingleTerminals(t, events)
		})
	}
}

func TestDay27C2CancelAroundSync(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cancelAt  string
		wantStage []string
	}{
		{name: "before_sync", cancelAt: "flush", wantStage: []string{"flush", "close"}},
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
			_, err := svc.StartSync(ctx, Request{
				TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "值"}), IncludeHeader: true,
			})
			if err == nil || !core.IsKind(err, core.ErrCanceled) {
				t.Fatalf("cancel at %s = %v, want canceled", tc.cancelAt, err)
			}
			svc.Close()
			ev := c9Terminal(t, events, c2OnlyTerminalID(t, events))
			if ev.State != "canceled" || !core.IsKind(ev.Err, core.ErrCanceled) {
				t.Fatalf("cancel terminal = %+v", ev)
			}
			if !reflect.DeepEqual(stages, tc.wantStage) {
				t.Fatalf("cancel stages = %v, want %v", stages, tc.wantStage)
			}
			c5AssertOldTarget(t, path, before)
			c5AssertNoPart(t, dir)
			c9AssertSingleTerminals(t, events)
		})
	}
}

func c2InstallHooks(svc *Service, stages *[]string, failStage string, cancel context.CancelFunc, cancelAt string) {
	svc.flushWriter = func(w *bufio.Writer) error {
		*stages = append(*stages, "flush")
		err := w.Flush()
		if failStage == "flush" {
			return errors.New("inject: flush failed")
		}
		if cancelAt == "flush" {
			cancel()
		}
		return err
	}
	svc.syncFile = func(f *os.File) error {
		*stages = append(*stages, "sync")
		if failStage == "sync" {
			return errors.New("inject: sync failed")
		}
		if err := f.Sync(); err != nil {
			return err
		}
		if cancelAt == "sync" {
			cancel()
		}
		return nil
	}
	svc.closeFile = func(f *os.File) error {
		*stages = append(*stages, "close")
		err := f.Close()
		if failStage == "close" {
			return errors.New("inject: close failed")
		}
		return err
	}
	svc.replaceFile = func(from, to string) error {
		*stages = append(*stages, "rename")
		return os.Rename(from, to)
	}
}

func c2ResetHooks(svc *Service) {
	svc.flushWriter = func(w *bufio.Writer) error { return w.Flush() }
	svc.syncFile = func(f *os.File) error { return f.Sync() }
	svc.closeFile = func(f *os.File) error { return f.Close() }
	svc.replaceFile = os.Rename
}

func c2OnlyTerminalID(t *testing.T, events *c9Events) core.TransferID {
	t.Helper()
	events.mu.Lock()
	defer events.mu.Unlock()
	if len(events.terminal) != 1 {
		t.Fatalf("terminal task count = %d, want 1", len(events.terminal))
	}
	for id := range events.terminal {
		return id
	}
	return ""
}
