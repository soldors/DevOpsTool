package export

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
	coreview "opstool/internal/core/result"
)

func TestNight30C26PathErrors(t *testing.T) {
	dir := t.TempDir()
	targetDir := filepath.Join(dir, "directory.csv")
	if err := os.Mkdir(targetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	parentFile := filepath.Join(dir, "parent")
	if err := os.WriteFile(parentFile, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{targetDir, filepath.Join(parentFile, "out.csv")} {
		svc := NewService(core.NewDispatcher())
		if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"x"}}, core.Column{Name: "v"})}); !core.IsKind(err, core.ErrStorage) {
			t.Fatalf("path %q error = %v", path, err)
		}
		svc.Close()
	}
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

func TestNight30C50TerminalSubscriptionOwnership(t *testing.T) {
	events := core.NewDispatcher()
	var mu sync.Mutex
	byID := map[string][]core.Event{}
	terminal := make(chan core.Event, 3)
	events.Subscribe(func(ev core.Event) {
		if ev.Kind != core.EventExport {
			return
		}
		mu.Lock()
		byID[ev.ID] = append(byID[ev.ID], ev)
		mu.Unlock()
		if isTerminalExport(ev.State) {
			terminal <- ev
		}
	})
	svc := NewService(events)
	svc.progressEvery = 1
	dir := t.TempDir()
	large := c9LargeSnapshot(50000)
	small := snap([][]string{{"small"}}, core.Column{Name: "v"})
	ids := make([]core.TransferID, 3)
	for i := range ids {
		snapshot := small
		if i == 1 {
			snapshot = large
		}
		id, err := svc.Start(context.Background(), Request{TargetPath: filepath.Join(dir, fmt.Sprintf("%d.csv", i)), Snapshot: snapshot, IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = id
	}
	svc.Cancel(ids[1])
	for i := 0; i < 3; i++ {
		select {
		case <-terminal:
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for task terminals")
		}
	}
	svc.Close()
	mu.Lock()
	defer mu.Unlock()
	if len(byID) != 3 {
		t.Fatalf("event task count = %d", len(byID))
	}
	for i, id := range ids {
		got := byID[string(id)]
		if len(got) < 2 || got[0].State != "running" || !strings.HasPrefix(string(id), "xfers-") {
			t.Fatalf("task %d events = %+v", i, got)
		}
		terminals := 0
		for j, ev := range got {
			if isTerminalExport(ev.State) {
				terminals++
				if j != len(got)-1 {
					t.Fatalf("event after terminal for %s", id)
				}
			}
		}
		want := "succeeded"
		if i == 1 {
			want = "canceled"
		}
		if terminals != 1 || got[len(got)-1].State != want {
			t.Fatalf("task %d terminal = %+v", i, got)
		}
	}
}

func TestNight30C51SparseProgress(t *testing.T) {
	for _, tc := range []struct {
		rows, every int
		want        []int64
	}{{1, 1, []int64{1}}, {1000, 1000, []int64{1000}}, {2500, 1000, []int64{1000, 2000}}} {
		t.Run(fmt.Sprintf("rows_%d_every_%d", tc.rows, tc.every), func(t *testing.T) {
			events := core.NewDispatcher()
			var progress []int64
			var outcome *Outcome
			events.Subscribe(func(ev core.Event) {
				if ev.Kind != core.EventExport {
					return
				}
				if p, ok := ev.Payload.(*Progress); ok {
					progress = append(progress, p.RowsWritten)
				}
				if ev.State == "succeeded" {
					outcome = ev.Payload.(*Outcome)
				}
			})
			svc := NewService(events)
			svc.progressEvery = int64(tc.every)
			path := filepath.Join(t.TempDir(), "progress.csv")
			if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: c9LargeSnapshot(tc.rows), IncludeHeader: true}); err != nil {
				t.Fatal(err)
			}
			svc.Close()
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(progress, tc.want) || outcome == nil || outcome.RowsWritten != int64(tc.rows) || outcome.Bytes != int64(len(data)) {
				t.Fatalf("progress=%v outcome=%+v bytes=%d", progress, outcome, len(data))
			}
		})
	}
}

func TestNight30C52SyncFailureWithConcurrentSuccess(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "old.csv")
	before := c5WriteOldTarget(t, oldPath)
	svc, events := c9NewService()
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	svc.syncFile = func(f *os.File) error {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
			return errors.New("inject: first sync failed")
		}
		return f.Sync()
	}
	failID, err := svc.Start(context.Background(), Request{TargetPath: oldPath, Snapshot: snap([][]string{{"bad"}}, core.Column{Name: "v"})})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, entered, "first sync")
	successPath := filepath.Join(dir, "success.csv")
	successID, err := svc.Start(context.Background(), Request{TargetPath: successPath, Snapshot: snap([][]string{{"good"}}, core.Column{Name: "v"})})
	if err != nil {
		t.Fatal(err)
	}
	if ev := c9WaitTerminal(t, events, successID); ev.State != "succeeded" {
		t.Fatalf("concurrent success = %+v", ev)
	}
	close(release)
	if ev := c9WaitTerminal(t, events, failID); ev.State != "failed" || !core.IsKind(ev.Err, core.ErrStorage) {
		t.Fatalf("concurrent failure = %+v", ev)
	}
	svc.Close()
	c5AssertOldTarget(t, oldPath, before)
	if got := c9ReadFile(t, successPath); !bytes.Contains(got, []byte("good")) {
		t.Fatalf("success file = %q", got)
	}
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
}

func TestNight30C58FailureRecoveryDiskDigest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recover.csv")
	before := c5WriteOldTarget(t, path)
	svc := NewService(core.NewDispatcher())
	svc.syncFile = func(*os.File) error { return errors.New("inject: sync failed") }
	if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "v"}), IncludeHeader: true}); !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("injected sync = %v", err)
	}
	afterFailure := c9ReadFile(t, path)
	if sha256.Sum256(afterFailure) != sha256.Sum256(before) {
		t.Fatal("failed export changed old digest")
	}
	c5AssertNoPart(t, dir)
	c2ResetHooks(svc)
	if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "v"}), IncludeHeader: true}); err != nil {
		t.Fatal(err)
	}
	svc.Close()
	after := c9ReadFile(t, path)
	records, err := csv.NewReader(bytes.NewReader(after[3:])).ReadAll()
	if err != nil || !reflect.DeepEqual(records, [][]string{{"v"}, {"new"}}) {
		t.Fatalf("recovery readback = %q, %v", records, err)
	}
	t.Logf("old_sha256=%x recovered_sha256=%x bytes=%d records=%q", sha256.Sum256(before), sha256.Sum256(after), len(after), records)
}

func TestNight30C29CrossArchDigest(t *testing.T) {
	data := make([][]string, 1000)
	for i := range data {
		data[i] = []string{fmt.Sprintf("%d", (i*37)%101), fmt.Sprintf("row-%04d", i)}
	}
	snapshot := snap(data, core.Column{Name: "n", TypeName: "numeric"}, core.Column{Name: "label"})
	view := coreview.New(snapshot)
	if err := view.Sort([]coreview.SortKey{{Column: 0}, {Column: 1, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]coreview.Filter{{Column: 0, Op: coreview.OpGe, Value: "50"}}); err != nil {
		t.Fatal(err)
	}
	rows := view.Rows()
	order := make([]int, len(rows))
	for i, row := range rows {
		order[i] = row.Index
	}
	path := filepath.Join(t.TempDir(), "digest.csv")
	svc := NewService(core.NewDispatcher())
	if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snapshot, Order: order, Columns: []int{1, 0}, IncludeHeader: true}); err != nil {
		t.Fatal(err)
	}
	svc.Close()
	dataBytes := c9ReadFile(t, path)
	t.Logf("digest=%x rows=%d bytes=%d first=%d last=%d", sha256.Sum256(dataBytes), len(rows), len(dataBytes), order[0], order[len(order)-1])
}
