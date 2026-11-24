package export

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestC9SameTargetControlledCommitOwnership(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shared.csv")
	before := c9WriteOldTarget(t, path)
	aRows := [][]string{{"a1"}, {"a2"}, {"a3"}}
	bRows := [][]string{{"b1"}, {"b2"}}
	aSnapshot := snap(aRows, core.Column{Name: "value"})
	bSnapshot := snap(bRows, core.Column{Name: "value"})
	svc, events := c9NewService()
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseFirst := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseFirst()
	var commits atomic.Int32
	svc.replaceFile = func(from, to string) error {
		if commits.Add(1) == 1 {
			close(entered)
			<-release
		}
		return os.Rename(from, to)
	}

	aID, err := svc.Start(context.Background(), Request{TargetPath: path, Snapshot: aSnapshot, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, entered, "first commit")
	bID, err := svc.Start(context.Background(), Request{TargetPath: path, Snapshot: bSnapshot, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	bEvent := c9WaitTerminal(t, events, bID)
	if bEvent.State != "succeeded" {
		t.Fatalf("second commit = %+v", bEvent)
	}
	bOutcome := c9Outcome(t, bEvent)
	bData, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c9AssertCSV(t, bData, bRows)
	if int64(len(bData)) != bOutcome.Bytes {
		t.Fatalf("second outcome bytes = %d, file = %d", bOutcome.Bytes, len(bData))
	}

	releaseFirst()
	aEvent := c9WaitTerminal(t, events, aID)
	if aEvent.State != "succeeded" {
		t.Fatalf("first commit = %+v", aEvent)
	}
	aOutcome := c9Outcome(t, aEvent)
	aData, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c9AssertCSV(t, aData, aRows)
	if int64(len(aData)) != aOutcome.Bytes || bytes.Equal(aData, before) {
		t.Fatalf("first outcome bytes = %d, file = %d", aOutcome.Bytes, len(aData))
	}
	if aOutcome.TransferID != aID || bOutcome.TransferID != bID || aOutcome.Path != path || bOutcome.Path != path {
		t.Fatalf("outcome ownership = %+v, %+v", aOutcome, bOutcome)
	}
	if aOutcome.RowsWritten != 3 || bOutcome.RowsWritten != 2 {
		t.Fatalf("outcome row ownership = %+v, %+v", aOutcome, bOutcome)
	}
	if commits.Load() != 2 {
		t.Fatalf("commit count = %d", commits.Load())
	}
	svc.Close()
	c9AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
}

func TestC9DifferentTargetsCancelIsolation(t *testing.T) {
	dir := t.TempDir()
	aPath := filepath.Join(dir, "a.csv")
	bPath := filepath.Join(dir, "b.csv")
	before := c9WriteOldTarget(t, aPath)
	large := c9LargeSnapshot(20000)
	small := snap([][]string{{"b1"}, {"b2"}}, core.Column{Name: "value"})
	svc, events := c9NewService()
	svc.progressEvery = 1
	started := make(chan core.TransferID, 2)
	cancelDecision := make(chan bool, 2)
	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	defer close(cancelDecision)
	events.dispatcher.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventExport && ev.State == "running" {
			if progress, ok := ev.Payload.(*Progress); ok && progress.RowsWritten == 1 {
				id := core.TransferID(ev.ID)
				started <- id
				if <-cancelDecision {
					cancelA()
				}
			}
		}
	})
	aID, err := svc.Start(ctxA, Request{TargetPath: aPath, Snapshot: large, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	bID, err := svc.Start(context.Background(), Request{TargetPath: bPath, Snapshot: small, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[core.TransferID]bool{}
	for len(seen) < 2 {
		id := c9WaitID(t, started)
		seen[id] = true
		cancelDecision <- id == aID
	}
	if !seen[aID] || !seen[bID] {
		t.Fatalf("started IDs = %v, want %v and %v", seen, aID, bID)
	}
	svc.Cancel("xfers-not-a-task")
	aEvent := c9WaitTerminal(t, events, aID)
	bEvent := c9WaitTerminal(t, events, bID)
	if aEvent.State != "canceled" || !core.IsKind(aEvent.Err, core.ErrCanceled) {
		t.Fatalf("canceled task = %+v", aEvent)
	}
	if bEvent.State != "succeeded" {
		t.Fatalf("independent task = %+v", bEvent)
	}
	c9AssertOldTarget(t, aPath, before)
	c9AssertCSV(t, c9ReadFile(t, bPath), [][]string{{"b1"}, {"b2"}})
	svc.Close()
	c9AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
}

func TestC9CloseCancelsRunningAndRejectsNewTasks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "closing.csv")
	before := c9WriteOldTarget(t, path)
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
	id, err := svc.Start(context.Background(), Request{TargetPath: path, Snapshot: c9LargeSnapshot(50000), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, started, "export progress")
	closed := make(chan struct{})
	go func() {
		svc.Close()
		close(closed)
	}()
	c9WaitClosed(t, svc)
	releaseProgress()
	c9WaitSignal(t, closed, "service close")
	ev := c9WaitTerminal(t, events, id)
	if ev.State != "canceled" || !core.IsKind(ev.Err, core.ErrCanceled) {
		t.Fatalf("close terminal = %+v", ev)
	}
	c9AssertOldTarget(t, path, before)
	if _, err := svc.Start(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"x"}}, core.Column{Name: "value"})}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("Start after Close = %v", err)
	}
	if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"x"}}, core.Column{Name: "value"})}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("StartSync after Close = %v", err)
	}
	c9AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
}

func TestC9CloseDuringCommitKeepsSuccess(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "commit.csv")
	before := c9WriteOldTarget(t, path)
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
	id, err := svc.Start(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, entered, "commit entry")
	closed := make(chan struct{})
	go func() {
		svc.Close()
		close(closed)
	}()
	c9WaitClosed(t, svc)
	releaseCommit()
	c9WaitSignal(t, closed, "service close")
	ev := c9WaitTerminal(t, events, id)
	if ev.State != "succeeded" {
		t.Fatalf("close during commit = %+v", ev)
	}
	c9AssertCSV(t, c9ReadFile(t, path), [][]string{{"new"}})
	if bytes.Equal(c9ReadFile(t, path), before) {
		t.Fatal("committed target retained old bytes")
	}
	c9AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
}

func TestC9StartCloseRaceTerminals(t *testing.T) {
	dir := t.TempDir()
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
				select {
				case <-started:
				default:
					close(started)
				}
				<-release
			}
		}
	})
	large := c9LargeSnapshot(50000)
	firstID, err := svc.Start(context.Background(), Request{TargetPath: filepath.Join(dir, "first.csv"), Snapshot: large, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, started, "initial export")

	const racers = 8
	gate := make(chan struct{})
	type result struct {
		id  core.TransferID
		err error
	}
	results := make(chan result, racers)
	var starts sync.WaitGroup
	for i := 0; i < racers; i++ {
		starts.Add(1)
		go func(i int) {
			defer starts.Done()
			<-gate
			id, err := svc.Start(context.Background(), Request{
				TargetPath: filepath.Join(dir, fmt.Sprintf("race-%d.csv", i)), Snapshot: large, IncludeHeader: true,
			})
			results <- result{id: id, err: err}
		}(i)
	}
	closed := make(chan struct{})
	go func() {
		<-gate
		svc.Close()
		close(closed)
	}()
	close(gate)
	starts.Wait()
	close(results)
	c9WaitClosed(t, svc)
	releaseProgress()
	c9WaitSignal(t, closed, "racing close")

	accepted := map[core.TransferID]bool{firstID: true}
	for res := range results {
		if res.err != nil {
			if !core.IsKind(res.err, core.ErrState) {
				t.Fatalf("racing Start error = %v", res.err)
			}
			continue
		}
		if accepted[res.id] {
			t.Fatalf("duplicate transfer ID %q", res.id)
		}
		accepted[res.id] = true
	}
	for id := range accepted {
		ev := c9WaitTerminal(t, events, id)
		if ev.State != "succeeded" && ev.State != "canceled" {
			t.Fatalf("racing terminal = %+v", ev)
		}
	}
	if ev := c9Terminal(t, events, firstID); ev.State != "canceled" {
		t.Fatalf("initial task should be canceled by Close: %+v", ev)
	}
	c9AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
}

type c9Events struct {
	dispatcher *core.Dispatcher
	mu         sync.Mutex
	terminal   map[core.TransferID][]core.Event
	changed    chan struct{}
}

func c9NewService() (*Service, *c9Events) {
	dispatcher := core.NewDispatcher()
	events := &c9Events{dispatcher: dispatcher, terminal: make(map[core.TransferID][]core.Event), changed: make(chan struct{}, 1)}
	dispatcher.Subscribe(func(ev core.Event) {
		if ev.Kind != core.EventExport || !isTerminalExport(ev.State) {
			return
		}
		events.mu.Lock()
		id := core.TransferID(ev.ID)
		events.terminal[id] = append(events.terminal[id], ev)
		events.mu.Unlock()
		select {
		case events.changed <- struct{}{}:
		default:
		}
	})
	return NewService(dispatcher), events
}

func (e *c9Events) snapshot(id core.TransferID) []core.Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]core.Event(nil), e.terminal[id]...)
}

func c9WaitTerminal(t *testing.T, events *c9Events, id core.TransferID) core.Event {
	t.Helper()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		if got := events.snapshot(id); len(got) != 0 {
			return got[0]
		}
		select {
		case <-events.changed:
		case <-timer.C:
			t.Fatalf("timed out waiting for terminal %s", id)
			return core.Event{}
		}
	}
}

func c9Terminal(t *testing.T, events *c9Events, id core.TransferID) core.Event {
	t.Helper()
	got := events.snapshot(id)
	if len(got) != 1 {
		t.Fatalf("terminal count for %s = %d", id, len(got))
	}
	return got[0]
}

func c9AssertSingleTerminals(t *testing.T, events *c9Events) {
	t.Helper()
	events.mu.Lock()
	defer events.mu.Unlock()
	for id, terminal := range events.terminal {
		if len(terminal) != 1 {
			t.Errorf("terminal count for %s = %d", id, len(terminal))
		}
	}
}

func c9Outcome(t *testing.T, ev core.Event) *Outcome {
	t.Helper()
	outcome, ok := ev.Payload.(*Outcome)
	if !ok {
		t.Fatalf("terminal payload = %T, want *Outcome", ev.Payload)
	}
	return outcome
}

func c9LargeSnapshot(rows int) *core.ResultSnapshot {
	snapshot := &core.ResultSnapshot{Columns: []core.Column{{Name: "value"}}, Rows: make([]core.Row, rows)}
	for i := range snapshot.Rows {
		snapshot.Rows[i] = core.Row{{Value: i, Text: fmt.Sprintf("row-%d", i)}}
	}
	return snapshot
}

func c9WriteOldTarget(t *testing.T, path string) []byte {
	t.Helper()
	before := []byte("old-target-bytes")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	return before
}

func c9AssertOldTarget(t *testing.T, path string, before []byte) {
	t.Helper()
	if after := c9ReadFile(t, path); !bytes.Equal(after, before) {
		t.Fatalf("old target changed: %q", after)
	}
}

func c9ReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func c9AssertCSV(t *testing.T, data []byte, rows [][]string) {
	t.Helper()
	if len(data) < 3 || !bytes.Equal(data[:3], []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("missing UTF-8 BOM")
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := append([][]string{{"value"}}, rows...)
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("CSV records = %q, want %q", records, want)
	}
}

func c9AssertNoPart(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".part") {
			t.Errorf("temporary file left: %s", entry.Name())
		}
	}
}

func c9WaitSignal(t *testing.T, signal <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", name)
	}
}

func c9WaitID(t *testing.T, ids <-chan core.TransferID) core.TransferID {
	t.Helper()
	select {
	case id := <-ids:
		return id
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for export start")
		return ""
	}
}

func c9WaitClosed(t *testing.T, svc *Service) {
	t.Helper()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		svc.mu.Lock()
		closed := svc.closed
		svc.mu.Unlock()
		if closed {
			return
		}
		select {
		case <-timer.C:
			t.Fatal("Close did not mark the service closed")
			return
		default:
			runtime.Gosched()
		}
	}
}
