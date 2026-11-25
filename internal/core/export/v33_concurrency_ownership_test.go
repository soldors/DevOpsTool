package export

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"opstool/internal/core"
)

func TestV33C3526ConcurrencyOwnership(t *testing.T) {
	t.Run("C3526", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "shared.csv")
		before := c9WriteOldTarget(t, path)
		service, events := c9NewService()
		arrived, release := v33BarrierClose(service, 2)
		defer release()
		aRows := [][]string{{"a1"}, {"a2"}, {"a3"}}
		bRows := [][]string{{"b1"}, {"b2"}}
		aID, err := service.Start(context.Background(), Request{TargetPath: path, Snapshot: snap(aRows, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		bID, err := service.Start(context.Background(), Request{TargetPath: path, Snapshot: snap(bRows, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		v33WaitBarrier(t, arrived, 2, "same-target close barrier")
		release()
		aEvent := c9WaitTerminal(t, events, aID)
		bEvent := c9WaitTerminal(t, events, bID)
		service.Close()
		if aEvent.State != "succeeded" || bEvent.State != "succeeded" {
			t.Fatalf("same-target terminals = %+v %+v", aEvent, bEvent)
		}
		aOutcome, bOutcome := c9Outcome(t, aEvent), c9Outcome(t, bEvent)
		if aOutcome.TransferID != aID || bOutcome.TransferID != bID || aOutcome.Path != path || bOutcome.Path != path {
			t.Fatalf("same-target ownership = %+v %+v", aOutcome, bOutcome)
		}
		data := c9ReadFile(t, path)
		if !v33CompleteCSV(data, aRows) && !v33CompleteCSV(data, bRows) {
			t.Fatalf("same-target file is mixed or incomplete: %q", data)
		}
		if string(data) == string(before) {
			t.Fatal("same-target file retained old bytes")
		}
		c5AssertNoPart(t, dir)
		c9AssertSingleTerminals(t, events)
	})

	t.Run("C3527", func(t *testing.T) {
		dir := t.TempDir()
		aPath, bPath := filepath.Join(dir, "a.csv"), filepath.Join(dir, "b.csv")
		service, events := c9NewService()
		arrived, release := v33BarrierClose(service, 2)
		defer release()
		aRows, bRows := [][]string{{"a1"}, {"a2"}}, [][]string{{"b1"}}
		aID, err := service.Start(context.Background(), Request{TargetPath: aPath, Snapshot: snap(aRows, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		bID, err := service.Start(context.Background(), Request{TargetPath: bPath, Snapshot: snap(bRows, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		v33WaitBarrier(t, arrived, 2, "different-target close barrier")
		release()
		aEvent, bEvent := c9WaitTerminal(t, events, aID), c9WaitTerminal(t, events, bID)
		service.Close()
		if aEvent.State != "succeeded" || bEvent.State != "succeeded" {
			t.Fatalf("different-target terminals = %+v %+v", aEvent, bEvent)
		}
		if !v33CompleteCSV(c9ReadFile(t, aPath), aRows) || !v33CompleteCSV(c9ReadFile(t, bPath), bRows) {
			t.Fatal("different-target files do not match their task snapshots")
		}
		c5AssertNoPart(t, dir)
		c9AssertSingleTerminals(t, events)
	})

	t.Run("C3528", func(t *testing.T) {
		dir := t.TempDir()
		aPath, bPath := filepath.Join(dir, "cancel.csv"), filepath.Join(dir, "success.csv")
		before := c9WriteOldTarget(t, aPath)
		service, events := c9NewService()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		aID, err := service.Start(ctx, Request{TargetPath: aPath, Snapshot: c9LargeSnapshot(1000), IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		bID, err := service.Start(context.Background(), Request{TargetPath: bPath, Snapshot: snap([][]string{{"b1"}}, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		aEvent, bEvent := c9WaitTerminal(t, events, aID), c9WaitTerminal(t, events, bID)
		service.Close()
		if aEvent.State != "canceled" || bEvent.State != "succeeded" {
			t.Fatalf("mixed terminals = %+v %+v", aEvent, bEvent)
		}
		c5AssertOldTarget(t, aPath, before)
		v33AssertRecords(t, c9ReadFile(t, bPath), [][]string{{"value"}, {"b1"}})
		c5AssertNoPart(t, dir)
		c9AssertSingleTerminals(t, events)
	})

	t.Run("C3529", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "late-terminal.csv")
		service, events := c9NewService()
		replace := service.replaceFile
		entered := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		releaseFirst := func() { once.Do(func() { close(release) }) }
		defer releaseFirst()
		var commits atomic.Int32
		service.replaceFile = func(from, to string) error {
			if commits.Add(1) == 1 {
				close(entered)
				<-release
			}
			return replace(from, to)
		}
		aRows, bRows := [][]string{{"a1"}, {"a2"}}, [][]string{{"b1"}}
		aID, err := service.Start(context.Background(), Request{TargetPath: path, Snapshot: snap(aRows, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		c9WaitSignal(t, entered, "first production replace")
		bID, err := service.Start(context.Background(), Request{TargetPath: path, Snapshot: snap(bRows, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		bEvent := c9WaitTerminal(t, events, bID)
		if bEvent.State != "succeeded" || !v33CompleteCSV(c9ReadFile(t, path), bRows) {
			t.Fatalf("second terminal/file = %+v %q", bEvent, c9ReadFile(t, path))
		}
		releaseFirst()
		aEvent := c9WaitTerminal(t, events, aID)
		service.Close()
		if aEvent.State != "succeeded" || !v33CompleteCSV(c9ReadFile(t, path), aRows) {
			t.Fatalf("late first terminal/file = %+v %q", aEvent, c9ReadFile(t, path))
		}
		if c9Outcome(t, aEvent).TransferID != aID || c9Outcome(t, bEvent).TransferID != bID {
			t.Fatal("late terminal changed task ownership")
		}
		c5AssertNoPart(t, dir)
		c9AssertSingleTerminals(t, events)
	})

	t.Run("C3530", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "sync-async.csv")
		service, events := c9NewService()
		replace := service.replaceFile
		entered := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		releaseSync := func() { once.Do(func() { close(release) }) }
		defer releaseSync()
		var commits atomic.Int32
		service.replaceFile = func(from, to string) error {
			if commits.Add(1) == 1 {
				close(entered)
				<-release
			}
			return replace(from, to)
		}
		type syncResult struct {
			id  core.TransferID
			err error
		}
		resultCh := make(chan syncResult, 1)
		syncRows, asyncRows := [][]string{{"sync1"}, {"sync2"}}, [][]string{{"async"}}
		go func() {
			id, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap(syncRows, core.Column{Name: "value"}), IncludeHeader: true})
			resultCh <- syncResult{id: id, err: err}
		}()
		c9WaitSignal(t, entered, "sync production replace")
		asyncID, err := service.Start(context.Background(), Request{TargetPath: path, Snapshot: snap(asyncRows, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		asyncEvent := c9WaitTerminal(t, events, asyncID)
		if asyncEvent.State != "succeeded" || !v33CompleteCSV(c9ReadFile(t, path), asyncRows) {
			t.Fatalf("async terminal/file = %+v %q", asyncEvent, c9ReadFile(t, path))
		}
		releaseSync()
		syncResultValue := <-resultCh
		service.Close()
		if syncResultValue.err != nil {
			t.Fatalf("sync export: %v", syncResultValue.err)
		}
		syncEvent := c9Terminal(t, events, syncResultValue.id)
		if syncEvent.State != "succeeded" || !v33CompleteCSV(c9ReadFile(t, path), syncRows) {
			t.Fatalf("sync terminal/file = %+v %q", syncEvent, c9ReadFile(t, path))
		}
		c5AssertNoPart(t, dir)
		c9AssertSingleTerminals(t, events)
	})
}

func v33BarrierClose(service *Service, count int) (<-chan struct{}, func()) {
	arrived := make(chan struct{}, count)
	releaseCh := make(chan struct{})
	var once sync.Once
	service.closeFile = func(file *os.File) error {
		err := file.Close()
		arrived <- struct{}{}
		<-releaseCh
		return err
	}
	return arrived, func() { once.Do(func() { close(releaseCh) }) }
}

func v33WaitBarrier(t *testing.T, arrived <-chan struct{}, count int, name string) {
	t.Helper()
	for i := 0; i < count; i++ {
		c9WaitSignal(t, arrived, name)
	}
}

func v33CompleteCSV(data []byte, rows [][]string) bool {
	records, err := c8ReadRecords(data)
	if err != nil {
		return false
	}
	want := append([][]string{{"value"}}, rows...)
	return len(records) == len(want) && reflectDeepRows(records, want)
}

func reflectDeepRows(a, b [][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}
		for j := range a[i] {
			if a[i][j] != b[i][j] {
				return false
			}
		}
	}
	return true
}
