package export

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"opstool/internal/core"
)

func TestV33C3521CancelStages(t *testing.T) {
	t.Run("C3521", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "before-write.csv")
		before := c5WriteOldTarget(t, path)
		service, events := c9NewService()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := service.StartSync(ctx, Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
		service.Close()
		if !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("before-write error = %v", err)
		}
		event := c9Terminal(t, events, c2OnlyTerminalID(t, events))
		if event.State != "canceled" || !core.IsKind(event.Err, core.ErrCanceled) {
			t.Fatalf("before-write terminal = %+v", event)
		}
		c5AssertOldTarget(t, path, before)
		c5AssertNoPart(t, dir)
	})
	t.Run("C3522", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "first-progress.csv")
		before := c5WriteOldTarget(t, path)
		service, events := c9NewService()
		service.progressEvery = 1
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		service.events.Subscribe(func(event core.Event) {
			if event.Kind == core.EventExport && event.State == "running" {
				if progress, ok := event.Payload.(*Progress); ok && progress.RowsWritten == 1 {
					cancel()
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
			t.Fatalf("first-progress terminal = %+v", event)
		}
		c5AssertOldTarget(t, path, before)
		c5AssertNoPart(t, dir)
	})
	t.Run("C3523", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "after-sync.csv")
		before := c5WriteOldTarget(t, path)
		service, events := c9NewService()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		stages := []string{}
		service.syncFile = func(file *os.File) error {
			stages = append(stages, "sync")
			if err := file.Sync(); err != nil {
				return err
			}
			cancel()
			return nil
		}
		service.replaceFile = func(string, string) error {
			stages = append(stages, "rename")
			return os.Rename("unused", "unused")
		}
		_, err := service.StartSync(ctx, Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
		service.Close()
		if !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("after-sync error = %v", err)
		}
		event := c9Terminal(t, events, c2OnlyTerminalID(t, events))
		if event.State != "canceled" || !reflect.DeepEqual(stages, []string{"sync"}) {
			t.Fatalf("after-sync terminal=%+v stages=%v", event, stages)
		}
		c5AssertOldTarget(t, path, before)
		c5AssertNoPart(t, dir)
	})
	t.Run("C3524", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "during-commit.csv")
		before := c5WriteOldTarget(t, path)
		service, events := c9NewService()
		entered := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		releaseCommit := func() { once.Do(func() { close(release) }) }
		defer releaseCommit()
		service.replaceFile = func(from, to string) error {
			close(entered)
			<-release
			return os.Rename(from, to)
		}
		id, err := service.Start(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"committed"}}, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		c9WaitSignal(t, entered, "commit entry")
		service.Cancel(id)
		releaseCommit()
		event := c9WaitTerminal(t, events, id)
		service.Close()
		if event.State != "succeeded" {
			t.Fatalf("during-commit terminal = %+v", event)
		}
		data := c9ReadFile(t, path)
		v33AssertRecords(t, data, [][]string{{"value"}, {"committed"}})
		if string(data) == string(before) {
			t.Fatal("commit-stage cancellation prevented a completed commit")
		}
		c5AssertNoPart(t, dir)
	})
	t.Run("C3525", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "after-complete.csv")
		service, events := c9NewService()
		id, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"done"}}, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		if event := c9Terminal(t, events, id); event.State != "succeeded" {
			t.Fatalf("completed terminal = %+v", event)
		}
		service.Cancel(id)
		service.Cancel("missing-transfer")
		service.Close()
		c9AssertSingleTerminals(t, events)
		v33AssertRecords(t, c9ReadFile(t, path), [][]string{{"value"}, {"done"}})
		c5AssertNoPart(t, dir)
	})
}
