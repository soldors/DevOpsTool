package export

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestV31C31Stages(t *testing.T) {
	t.Run("C3271", func(t *testing.T) { testV31C3271(t) })
	t.Run("C3272", func(t *testing.T) { testV31C3272(t) })
	t.Run("C3273", func(t *testing.T) { testV31C3273(t) })
	t.Run("C3274", func(t *testing.T) { testV31C3274(t) })
	t.Run("C3275", func(t *testing.T) { testV31C3275(t) })
	t.Run("C3276", func(t *testing.T) { testV31C3276(t) })
	t.Run("C3277", func(t *testing.T) { testV31C3277(t) })
	t.Run("C3278", func(t *testing.T) { testV31C3278(t) })
	t.Run("C3279", func(t *testing.T) { testV31C3279(t) })
	t.Run("C3280", func(t *testing.T) { testV31C3280(t) })
}

func testV31C3271(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "before-first.csv")
	before := c5WriteOldTarget(t, path)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	service, events := c9NewService()
	_, err := service.StartSync(ctx, Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
	service.Close()
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("pre-row cancel error = %v", err)
	}
	event := c9Terminal(t, events, c2OnlyTerminalID(t, events))
	if event.State != "canceled" || !core.IsKind(event.Err, core.ErrCanceled) {
		t.Fatalf("pre-row terminal = %+v", event)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("cancel_before_first_row=true terminal=canceled old_target=unchanged temp_residue=0")
}

func testV31C3272(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "during-write.csv")
	before := c5WriteOldTarget(t, path)
	service, events := c9NewService()
	service.progressEvery = 1
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var once sync.Once
	events.dispatcher.Subscribe(func(event core.Event) {
		if event.Kind == core.EventExport && event.State == "running" {
			if progress, ok := event.Payload.(*Progress); ok && progress.RowsWritten >= 5 {
				once.Do(cancel)
			}
		}
	})
	id, err := service.Start(ctx, Request{TargetPath: path, Snapshot: c9LargeSnapshot(1000), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	event := c9WaitTerminal(t, events, id)
	service.Close()
	if event.State != "canceled" || !core.IsKind(event.Err, core.ErrCanceled) {
		t.Fatalf("mid-write terminal = %+v", event)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("cancel_after_rows=5 terminal=canceled old_target=unchanged temp_residue=0")
}

func testV31C3273(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "flush-fail.csv")
	before := c5WriteOldTarget(t, path)
	service, events := c9NewService()
	stages := []string{}
	c2InstallHooks(service, &stages, "flush", nil, "")
	_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
	service.Close()
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("flush failure = %v", err)
	}
	event := c9Terminal(t, events, c2OnlyTerminalID(t, events))
	if event.State != "failed" || !core.IsKind(event.Err, core.ErrStorage) || !reflect.DeepEqual(stages, []string{"flush", "close"}) {
		t.Fatalf("flush terminal/stages = %+v %v", event, stages)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("flush_injection=failed terminal=failed kind=storage stages=flush,close old_target=unchanged")
}

func testV31C3274(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sync-fail.csv")
	before := c5WriteOldTarget(t, path)
	service, events := c9NewService()
	stages := []string{}
	c2InstallHooks(service, &stages, "sync", nil, "")
	_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
	service.Close()
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("sync failure = %v", err)
	}
	event := c9Terminal(t, events, c2OnlyTerminalID(t, events))
	if event.State != "failed" || !core.IsKind(event.Err, core.ErrStorage) || !reflect.DeepEqual(stages, []string{"flush", "sync", "close"}) {
		t.Fatalf("sync terminal/stages = %+v %v", event, stages)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("sync_injection=failed terminal=failed kind=storage stages=flush,sync,close old_target=unchanged")
}

func testV31C3275(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "close-fail.csv")
	before := c5WriteOldTarget(t, path)
	service, events := c9NewService()
	stages := []string{}
	c2InstallHooks(service, &stages, "close", nil, "")
	_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("close failure = %v", err)
	}
	failed := c9Terminal(t, events, c2OnlyTerminalID(t, events))
	if failed.State != "failed" || !core.IsKind(failed.Err, core.ErrStorage) || !reflect.DeepEqual(stages, []string{"flush", "sync", "close"}) {
		t.Fatalf("close terminal/stages = %+v %v", failed, stages)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c2ResetHooks(service)
	retryID, retryErr := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"retry"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if retryErr != nil {
		t.Fatal(retryErr)
	}
	retry := c9Terminal(t, events, retryID)
	service.Close()
	if retry.State != "succeeded" {
		t.Fatalf("retry terminal = %+v", retry)
	}
	data := c9ReadFile(t, path)
	if string(data) == string(before) || !bytes.Contains(data, []byte("retry")) {
		t.Fatalf("retry data = %q", data)
	}
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("close_injection=failed stages=flush,sync,close old_target=unchanged immediate_retry=success")
}

func testV31C3276(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "deadline.csv")
	before := c5WriteOldTarget(t, path)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	service, events := c9NewService()
	service.flushWriter = func(writer *bufio.Writer) error {
		<-ctx.Done()
		return writer.Flush()
	}
	_, err := service.StartSync(ctx, Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
	service.Close()
	if !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("deadline error = %v", err)
	}
	event := c9Terminal(t, events, c2OnlyTerminalID(t, events))
	if event.State != "failed" || !core.IsKind(event.Err, core.ErrTimeout) {
		t.Fatalf("deadline terminal = %+v", event)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("deadline_before_commit=true terminal=failed kind=timeout old_target=unchanged temp_residue=0")
}

func testV31C3277(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "after-commit.csv")
	before := c5WriteOldTarget(t, path)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service, events := c9NewService()
	service.replaceFile = func(from, to string) error {
		if err := os.Rename(from, to); err != nil {
			return err
		}
		cancel()
		return nil
	}
	id, err := service.StartSync(ctx, Request{TargetPath: path, Snapshot: snap([][]string{{"committed"}}, core.Column{Name: "value"}), IncludeHeader: true})
	service.Close()
	if err != nil {
		t.Fatalf("commit-stage cancel returned error: %v", err)
	}
	event := c9Terminal(t, events, id)
	if event.State != "succeeded" || !bytes.Contains(c9ReadFile(t, path), []byte("committed")) || bytes.Equal(c9ReadFile(t, path), before) {
		t.Fatalf("post-commit cancel changed outcome: %+v", event)
	}
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("cancel_after_commit=true terminal=succeeded committed_file=retained")
}

func testV31C3278(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "closing.csv")
	before := c5WriteOldTarget(t, path)
	service, events := c9NewService()
	service.progressEvery = 1
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseProgress := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseProgress()
	events.dispatcher.Subscribe(func(event core.Event) {
		if event.Kind == core.EventExport && event.State == "running" {
			if progress, ok := event.Payload.(*Progress); ok && progress.RowsWritten == 1 {
				close(started)
				<-release
			}
		}
	})
	id, err := service.Start(context.Background(), Request{TargetPath: path, Snapshot: c9LargeSnapshot(1000), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, started, "write progress")
	closed := make(chan struct{})
	go func() { service.Close(); close(closed) }()
	c9WaitClosed(t, service)
	releaseProgress()
	c9WaitSignal(t, closed, "service close")
	event := c9Terminal(t, events, id)
	if event.State != "canceled" || !core.IsKind(event.Err, core.ErrCanceled) {
		t.Fatalf("close terminal = %+v", event)
	}
	if _, err := service.Start(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"x"}}, core.Column{Name: "value"})}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("Start after Close = %v", err)
	}
	if _, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"x"}}, core.Column{Name: "value"})}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("StartSync after Close = %v", err)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("close_during_write=true active=canceled new_async=rejected new_sync=rejected old_target=unchanged")
}

func testV31C3279(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "retry.csv")
	before := c5WriteOldTarget(t, path)
	service, events := c9NewService()
	attempts := 0
	service.replaceFile = func(from, to string) error {
		attempts++
		if attempts == 1 {
			return errors.New("inject: first replace denied")
		}
		return os.Rename(from, to)
	}
	_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"first"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("first attempt = %v", err)
	}
	failed := c9Terminal(t, events, c2OnlyTerminalID(t, events))
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	retryID, retryErr := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"second"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if retryErr != nil {
		t.Fatal(retryErr)
	}
	retry := c9Terminal(t, events, retryID)
	service.Close()
	if failed.State != "failed" || retry.State != "succeeded" || attempts != 2 || !bytes.Contains(c9ReadFile(t, path), []byte("second")) {
		t.Fatalf("retry result = %+v %+v attempts=%d", failed, retry, attempts)
	}
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("same_target_retry=true attempts=2 first=failed second=succeeded content=second")
}

func testV31C3280(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "progress.csv")
	service, events := c9NewService()
	service.progressEvery = 1
	var mu sync.Mutex
	var progress []int64
	events.dispatcher.Subscribe(func(event core.Event) {
		if event.Kind == core.EventExport && event.State == "running" {
			if value, ok := event.Payload.(*Progress); ok {
				mu.Lock()
				progress = append(progress, value.RowsWritten)
				mu.Unlock()
			}
		}
	})
	id, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: c9LargeSnapshot(100), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	service.Close()
	event := c9Terminal(t, events, id)
	outcome := c9Outcome(t, event)
	mu.Lock()
	gotProgress := append([]int64(nil), progress...)
	mu.Unlock()
	if len(gotProgress) != 100 {
		t.Fatalf("progress events = %d", len(gotProgress))
	}
	for i, value := range gotProgress {
		if value != int64(i+1) {
			t.Fatalf("progress[%d] = %d", i, value)
		}
	}
	if event.State != "succeeded" || outcome.RowsWritten != 100 || outcome.Bytes != int64(len(c9ReadFile(t, path))) {
		t.Fatalf("progress terminal/outcome = %+v %+v", event, outcome)
	}
	c9AssertSingleTerminals(t, events)
	t.Logf("progress_events=100 monotonic=true last=100 terminal_count=1 outcome_rows=100")
}
