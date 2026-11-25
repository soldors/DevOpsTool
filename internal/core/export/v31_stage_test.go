package export

import (
	"bytes"
	"context"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"opstool/internal/core"
)

func TestV31C31Stages(t *testing.T) {
	t.Run("C3271", func(t *testing.T) { testV31C3271(t) })
	t.Run("C3272", func(t *testing.T) { testV31C3272(t) })
	t.Run("C3273", func(t *testing.T) { testV31C3273(t) })
	t.Run("C3274", func(t *testing.T) { testV31C3274(t) })
	t.Run("C3275", func(t *testing.T) { testV31C3275(t) })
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
