package export

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestV31C31Concurrency(t *testing.T) {
	t.Run("C3281", func(t *testing.T) { testV31C3281(t) })
	t.Run("C3282", func(t *testing.T) { testV31C3282(t) })
	t.Run("C3283", func(t *testing.T) { testV31C3283(t) })
	t.Run("C3284", func(t *testing.T) { testV31C3284(t) })
	t.Run("C3285", func(t *testing.T) { testV31C3285(t) })
}

func testV31C3281(t *testing.T) {
	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.csv")
	bPath := filepath.Join(dir, "b.csv")
	service, events := c9NewService()
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseCommits := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseCommits()
	service.replaceFile = func(from, to string) error {
		entered <- struct{}{}
		<-release
		return os.Rename(from, to)
	}
	aID, err := service.Start(context.Background(), Request{TargetPath: aPath, Snapshot: snap([][]string{{"a1"}, {"a2"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	bID, err := service.Start(context.Background(), Request{TargetPath: bPath, Snapshot: snap([][]string{{"b1"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		select {
		case <-entered:
		case <-time.After(10 * time.Second):
			t.Fatal("concurrent commit did not enter")
		}
	}
	releaseCommits()
	aEvent := c9WaitTerminal(t, events, aID)
	bEvent := c9WaitTerminal(t, events, bID)
	service.Close()
	if aEvent.State != "succeeded" || bEvent.State != "succeeded" {
		t.Fatalf("different-target terminals = %+v %+v", aEvent, bEvent)
	}
	aOutcome, bOutcome := c9Outcome(t, aEvent), c9Outcome(t, bEvent)
	if aOutcome.TransferID != aID || bOutcome.TransferID != bID || aOutcome.Path != aPath || bOutcome.Path != bPath {
		t.Fatalf("event isolation outcomes = %+v %+v", aOutcome, bOutcome)
	}
	c9AssertCSV(t, c9ReadFile(t, aPath), [][]string{{"a1"}, {"a2"}})
	c9AssertCSV(t, c9ReadFile(t, bPath), [][]string{{"b1"}})
	c9AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("different_targets=2 concurrent_commits=2 event_ids_isolated=true files=complete")
}

func testV31C3282(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shared.csv")
	before := c9WriteOldTarget(t, path)
	service, events := c9NewService()
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseFirst := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseFirst()
	var commits atomic.Int32
	service.replaceFile = func(from, to string) error {
		if commits.Add(1) == 1 {
			close(entered)
			<-release
		}
		return os.Rename(from, to)
	}
	aID, err := service.Start(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"a1"}, {"a2"}, {"a3"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, entered, "first commit")
	bID, err := service.Start(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"b1"}, {"b2"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	bEvent := c9WaitTerminal(t, events, bID)
	if bEvent.State != "succeeded" {
		t.Fatalf("second commit = %+v", bEvent)
	}
	bData := c9ReadFile(t, path)
	c9AssertCSV(t, bData, [][]string{{"b1"}, {"b2"}})
	releaseFirst()
	aEvent := c9WaitTerminal(t, events, aID)
	service.Close()
	if aEvent.State != "succeeded" {
		t.Fatalf("first commit = %+v", aEvent)
	}
	aData := c9ReadFile(t, path)
	c9AssertCSV(t, aData, [][]string{{"a1"}, {"a2"}, {"a3"}})
	if bytes.Equal(aData, before) || bytes.Equal(aData, bData) || commits.Load() != 2 {
		t.Fatalf("same-target complete versions mismatch: commits=%d", commits.Load())
	}
	c9AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("same_target_interleaved=true observed_versions=complete_b,complete_a commits=2")
}

func testV31C3283(t *testing.T) {
	dir := t.TempDir()
	failPath := filepath.Join(dir, "fail.csv")
	okPath := filepath.Join(dir, "ok.csv")
	before := c9WriteOldTarget(t, failPath)
	service, events := c9NewService()
	service.replaceFile = func(from, to string) error {
		if strings.HasSuffix(strings.ToLower(to), "fail.csv") {
			return errors.New("inject: write failed")
		}
		return os.Rename(from, to)
	}
	failID, err := service.Start(context.Background(), Request{TargetPath: failPath, Snapshot: snap([][]string{{"bad"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	okID, err := service.Start(context.Background(), Request{TargetPath: okPath, Snapshot: snap([][]string{{"good"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	failed := c9WaitTerminal(t, events, failID)
	succeeded := c9WaitTerminal(t, events, okID)
	service.Close()
	if failed.State != "failed" || !core.IsKind(failed.Err, core.ErrStorage) || succeeded.State != "succeeded" {
		t.Fatalf("mixed terminals = %+v %+v", failed, succeeded)
	}
	if failed.ID != string(failID) || succeeded.ID != string(okID) {
		t.Fatalf("mixed event IDs = %q %q", failed.ID, succeeded.ID)
	}
	c9AssertOldTarget(t, failPath, before)
	c9AssertCSV(t, c9ReadFile(t, okPath), [][]string{{"good"}})
	c9AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("one_failure_one_success=true fail_id_isolated=true old_fail_target=unchanged success_file=complete")
}

func testV31C3284(t *testing.T) {
	dir := t.TempDir()
	cancelPath := filepath.Join(dir, "cancel.csv")
	okPath := filepath.Join(dir, "ok.csv")
	before := c9WriteOldTarget(t, cancelPath)
	service, events := c9NewService()
	service.progressEvery = 1
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	progressSeen := make(chan struct{})
	var once sync.Once
	events.dispatcher.Subscribe(func(event core.Event) {
		if event.Kind == core.EventExport && event.State == "running" {
			if progress, ok := event.Payload.(*Progress); ok && progress.RowsWritten == 1 {
				once.Do(func() { close(progressSeen) })
			}
		}
	})
	cancelID, err := service.Start(ctx, Request{TargetPath: cancelPath, Snapshot: c9LargeSnapshot(1000), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, progressSeen, "cancel-task progress")
	cancel()
	okID, err := service.Start(context.Background(), Request{TargetPath: okPath, Snapshot: snap([][]string{{"ok"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	canceled := c9WaitTerminal(t, events, cancelID)
	succeeded := c9WaitTerminal(t, events, okID)
	service.Close()
	if canceled.State != "canceled" || !core.IsKind(canceled.Err, core.ErrCanceled) || succeeded.State != "succeeded" {
		t.Fatalf("cancel/success terminals = %+v %+v", canceled, succeeded)
	}
	c9AssertOldTarget(t, cancelPath, before)
	c9AssertCSV(t, c9ReadFile(t, okPath), [][]string{{"ok"}})
	c9AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("one_cancel_one_success=true cleanup=complete event_ids_isolated=true")
}

func testV31C3285(t *testing.T) {
	dir := t.TempDir()
	asyncPath := filepath.Join(dir, "async.csv")
	syncPath := filepath.Join(dir, "sync.csv")
	service, events := c9NewService()
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseAsync := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseAsync()
	service.replaceFile = func(from, to string) error {
		if strings.HasSuffix(strings.ToLower(to), "async.csv") {
			close(entered)
			<-release
		}
		return os.Rename(from, to)
	}
	asyncID, err := service.Start(context.Background(), Request{TargetPath: asyncPath, Snapshot: snap([][]string{{"async"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, entered, "async commit")
	type syncResult struct {
		id  core.TransferID
		err error
	}
	result := make(chan syncResult, 1)
	go func() {
		id, runErr := service.StartSync(context.Background(), Request{TargetPath: syncPath, Snapshot: snap([][]string{{"sync"}}, core.Column{Name: "value"}), IncludeHeader: true})
		result <- syncResult{id: id, err: runErr}
	}()
	var sync syncResult
	select {
	case sync = <-result:
	case <-time.After(10 * time.Second):
		t.Fatal("sync export did not finish while async blocked")
	}
	if sync.err != nil {
		t.Fatal(sync.err)
	}
	releaseAsync()
	asyncEvent := c9WaitTerminal(t, events, asyncID)
	syncEvent := c9WaitTerminal(t, events, sync.id)
	service.Close()
	if asyncEvent.State != "succeeded" || syncEvent.State != "succeeded" || asyncID == sync.id {
		t.Fatalf("mixed entry ownership = %+v %+v ids=%q,%q", asyncEvent, syncEvent, asyncID, sync.id)
	}
	if c9Outcome(t, asyncEvent).Path != asyncPath || c9Outcome(t, syncEvent).Path != syncPath {
		t.Fatalf("mixed entry paths = %+v %+v", c9Outcome(t, asyncEvent), c9Outcome(t, syncEvent))
	}
	c9AssertCSV(t, c9ReadFile(t, asyncPath), [][]string{{"async"}})
	c9AssertCSV(t, c9ReadFile(t, syncPath), [][]string{{"sync"}})
	c9AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("mixed_sync_async=true async_and_sync_ids_distinct=true path_ownership=correct")
}
