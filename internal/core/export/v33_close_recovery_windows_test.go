//go:build windows

package export

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/windows"

	"opstool/internal/core"
)

func TestV33C3536CloseRecovery(t *testing.T) {
	t.Run("C3536", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "closed.csv")
		service := NewService(core.NewDispatcher())
		service.Close()
		request := Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true}
		if _, err := service.Start(context.Background(), request); !core.IsKind(err, core.ErrState) {
			t.Fatalf("Start after Close = %v", err)
		}
		if _, err := service.StartSync(context.Background(), request); !core.IsKind(err, core.ErrState) {
			t.Fatalf("StartSync after Close = %v", err)
		}
		if v33TaskCount(service) != 0 {
			t.Fatal("closed service retained tasks")
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("closed service created target: %v", err)
		}
		c5AssertNoPart(t, dir)
	})
	t.Run("C3537", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "inflight-close.csv")
		before := c5WriteOldTarget(t, path)
		service, events := c9NewService()
		service.progressEvery = 1
		started := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		releaseProgress := func() { once.Do(func() { close(release) }) }
		defer releaseProgress()
		service.events.Subscribe(func(event core.Event) {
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
		c9WaitSignal(t, started, "in-flight progress")
		closed := make(chan struct{})
		go func() { service.Close(); close(closed) }()
		c9WaitClosed(t, service)
		releaseProgress()
		c9WaitSignal(t, closed, "in-flight close")
		event := c9Terminal(t, events, id)
		if event.State != "canceled" || v33TaskCount(service) != 0 {
			t.Fatalf("in-flight close terminal=%+v tasks=%d", event, v33TaskCount(service))
		}
		c5AssertOldTarget(t, path, before)
		c5AssertNoPart(t, dir)
	})
	t.Run("C3538", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "commit-close.csv")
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
		c9WaitSignal(t, entered, "close commit entry")
		closed := make(chan struct{})
		go func() { service.Close(); close(closed) }()
		c9WaitClosed(t, service)
		releaseCommit()
		c9WaitSignal(t, closed, "commit close")
		event := c9Terminal(t, events, id)
		if event.State != "succeeded" || v33TaskCount(service) != 0 {
			t.Fatalf("commit close terminal=%+v tasks=%d", event, v33TaskCount(service))
		}
		data := c9ReadFile(t, path)
		v33AssertRecords(t, data, [][]string{{"value"}, {"committed"}})
		if string(data) == string(before) {
			t.Fatal("close during commit retained old bytes")
		}
		c5AssertNoPart(t, dir)
	})
	t.Run("C3539", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "reopen.csv")
		before := c5WriteOldTarget(t, path)
		oldService := NewService(core.NewDispatcher())
		oldService.Close()
		newService, events := c9NewService()
		id, err := newService.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"reopened"}}, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatalf("immediate new service: %v", err)
		}
		newService.Close()
		if event := c9Terminal(t, events, id); event.State != "succeeded" {
			t.Fatalf("reopened terminal = %+v", event)
		}
		v33AssertRecords(t, c9ReadFile(t, path), [][]string{{"value"}, {"reopened"}})
		if string(c9ReadFile(t, path)) == string(before) {
			t.Fatal("immediate reopen retained old bytes")
		}
		if _, err := oldService.Start(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"x"}}, core.Column{Name: "value"})}); !core.IsKind(err, core.ErrState) {
			t.Fatalf("old service reopened unexpectedly: %v", err)
		}
		c5AssertNoPart(t, dir)
	})
	t.Run("C3540", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "conflict-retry.csv")
		before := c5WriteOldTarget(t, path)
		reader := v33OpenWindowsReader(t, path, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE)
		first := NewService(core.NewDispatcher())
		request := Request{TargetPath: path, Snapshot: snap([][]string{{"retry"}}, core.Column{Name: "value"}), IncludeHeader: true}
		if _, err := first.StartSync(context.Background(), request); !core.IsKind(err, core.ErrStorage) {
			t.Fatalf("locked first attempt = %v", err)
		}
		first.Close()
		c5AssertOldTarget(t, path, before)
		c5AssertNoPart(t, dir)
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
		second, events := c9NewService()
		id, err := second.StartSync(context.Background(), request)
		if err != nil {
			t.Fatalf("conflict retry: %v", err)
		}
		second.Close()
		if event := c9Terminal(t, events, id); event.State != "succeeded" {
			t.Fatalf("conflict retry terminal = %+v", event)
		}
		v33AssertRecords(t, c9ReadFile(t, path), [][]string{{"value"}, {"retry"}})
		c5AssertNoPart(t, dir)
	})
}

func v33TaskCount(service *Service) int {
	service.mu.Lock()
	defer service.mu.Unlock()
	return len(service.tasks)
}
