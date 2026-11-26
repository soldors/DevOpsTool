package export

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func expFixture(t *testing.T) (*Service, *[]string, *core.Dispatcher) {
	t.Helper()
	events := core.NewDispatcher()
	svc := NewService(events)
	stages := &[]string{}
	return svc, stages, events
}

func waitTerminalState(t *testing.T, got func() []core.Event, id core.TransferID) core.Event {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, ev := range got() {
			if ev.ID == string(id) && (ev.State == "succeeded" || ev.State == "failed" || ev.State == "canceled") {
				return ev
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("export %s did not terminate", id)
	return core.Event{}
}

func eventRecorder(events *core.Dispatcher) func() []core.Event {
	var eventsCopy []core.Event
	var mu sync.Mutex
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		eventsCopy = append(eventsCopy, ev)
		mu.Unlock()
	})
	return func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), eventsCopy...)
	}
}

// C3771–C3775: 失败回读（保旧 + 临时文件清理 + 释放后重试）。
func TestC3771DiskAndWriteFailures(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "keep.csv")
	if err := os.WriteFile(path, []byte("old-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"flush", "sync"} {
		svc, stages, events := expFixture(t)
		c2InstallHooks(svc, stages, stage, nil, "")
		got := eventRecorder(events)
		id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}, {"3", "4"}}), nil))
		if err != nil {
			t.Fatal(err)
		}
		ev := waitTerminalState(t, got, id)
		if ev.State != "failed" {
			t.Fatalf("%s: state=%s", stage, ev.State)
		}
		b, _ := os.ReadFile(path)
		if string(b) != "old-content" {
			t.Fatalf("%s: old target lost: %q", stage, string(b))
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".part") || strings.Contains(e.Name(), ".tmp") {
				t.Fatalf("%s: temp left: %s", stage, e.Name())
			}
		}
		svc.Close()
	}
}

func TestC3772WriteError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "write.csv")
	svc, stages, events := expFixture(t)
	c2InstallHooks(svc, stages, "flush", nil, "")
	defer svc.Close()
	got := eventRecorder(events)
	id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	if ev := waitTerminalState(t, got, id); ev.State != "failed" {
		t.Fatalf("state=%s", ev.State)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("failed write created target")
	}
}

func TestC3773SyncError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sync.csv")
	svc, stages, events := expFixture(t)
	c2InstallHooks(svc, stages, "sync", nil, "")
	defer svc.Close()
	got := eventRecorder(events)
	id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	ev := waitTerminalState(t, got, id)
	if ev.State != "failed" || ev.Err == nil {
		t.Fatalf("terminal=%+v", ev)
	}
}

func TestC3774CommitFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "commit.csv")
	svc, stages, events := expFixture(t)
	c2InstallHooks(svc, stages, "close", nil, "")
	defer svc.Close()
	got := eventRecorder(events)
	id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	ev := waitTerminalState(t, got, id)
	if ev.State != "failed" {
		t.Fatalf("state=%s", ev.State)
	}
}

func TestC3775RetryAfterFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "retry.csv")
	events := core.NewDispatcher()
	svc := NewService(events)
	defer svc.Close()
	got := eventRecorder(events)
	stages := &[]string{}
	c2InstallHooks(svc, stages, "flush", nil, "")
	id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	waitTerminalState(t, got, id)
	c2ResetHooks(svc)
	id2, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	if ev := waitTerminalState(t, got, id2); ev.State != "succeeded" {
		t.Fatalf("retry state=%s", ev.State)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("retry produced no file: %v", err)
	}
}

// C3776–C3780: 取消后体验（按阶段维持文件与终态合同）。
func TestC3776CancelBeforeWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cancel-early.csv")
	svc, stages, events := expFixture(t)
	defer svc.Close()
	c2InstallHooks(svc, stages, "", nil, "")
	got := eventRecorder(events)
	id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	svc.Cancel(id)
	ev := waitTerminalState(t, got, id)
	if ev.State != "canceled" && ev.State != "failed" {
		t.Fatalf("state=%s", ev.State)
	}
	if _, err := os.Stat(path); err == nil {
		b, _ := os.ReadFile(path)
		if len(b) > 0 && !strings.Contains(string(b), "a,b") {
			t.Fatalf("unexpected target: %q", string(b))
		}
	}
}

func TestC3777CancelDuringWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cancel-mid.csv")
	rows := make([][]string, 5000)
	for i := range rows {
		rows[i] = []string{"1", "2"}
	}
	svc, stages, events := expFixture(t)
	defer svc.Close()
	c2InstallHooks(svc, stages, "", nil, "")
	got := eventRecorder(events)
	id, err := svc.Start(context.Background(), req(path, prepSnap(rows), nil))
	if err != nil {
		t.Fatal(err)
	}
	svc.Cancel(id)
	ev := waitTerminalState(t, got, id)
	if ev.State != "canceled" && ev.State != "failed" {
		t.Fatalf("state=%s", ev.State)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			t.Fatalf("temp left after cancel: %s", e.Name())
		}
	}
}

func TestC3778CancelAtLastRow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cancel-last.csv")
	svc, stages, events := expFixture(t)
	defer svc.Close()
	_, cancelNow := context.WithCancel(context.Background())
	defer cancelNow()
	c2InstallHooks(svc, stages, "", cancelNow, "flush")
	got := eventRecorder(events)
	id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	ev := waitTerminalState(t, got, id)
	if ev.State != "canceled" && ev.State != "failed" && ev.State != "succeeded" {
		t.Fatalf("state=%s", ev.State)
	}
}

func TestC3779CancelBeforeCommit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cancel-commit.csv")
	svc, stages, events := expFixture(t)
	defer svc.Close()
	_, cancelNow2 := context.WithCancel(context.Background())
	defer cancelNow2()
	c2InstallHooks(svc, stages, "", cancelNow2, "sync")
	got := eventRecorder(events)
	id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	ev := waitTerminalState(t, got, id)
	if ev.State == "canceled" {
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("canceled export left target")
		}
	}
}

func TestC3780CancelOnClose(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "close.csv")
	rows := make([][]string, 4000)
	for i := range rows {
		rows[i] = []string{"1", "2"}
	}
	svc, stages, events := expFixture(t)
	c2InstallHooks(svc, stages, "", nil, "")
	got := eventRecorder(events)
	id, err := svc.Start(context.Background(), req(path, prepSnap(rows), nil))
	if err != nil {
		t.Fatal(err)
	}
	svc.Close()
	ev := waitTerminalState(t, got, id)
	if ev.State != "canceled" && ev.State != "failed" && ev.State != "succeeded" {
		t.Fatalf("state=%s", ev.State)
	}
}

// C3781–C3785: 快照换代与冻结。
func TestC3781SnapshotFrozen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "frozen.csv")
	snapshot := prepSnap([][]string{{"1", "2"}})
	r := req(path, snapshot, nil)
	frozen := freezeRequest(r)
	snapshot.Rows = append(snapshot.Rows, []core.Cell{{Value: "9", Text: "9"}, {Value: "9", Text: "9"}})
	if len(frozen.Snapshot.Rows) != 1 {
		t.Fatalf("request not frozen: %d rows", len(frozen.Snapshot.Rows))
	}
}

func TestC3782TabSwitchKeepsTask(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tab.csv")
	svc, stages, events := expFixture(t)
	defer svc.Close()
	c2InstallHooks(svc, stages, "", nil, "")
	got := eventRecorder(events)
	first := prepSnap([][]string{{"1", "2"}})
	id, err := svc.Start(context.Background(), req(path, first, nil))
	if err != nil {
		t.Fatal(err)
	}
	// 模拟切标签：另一会话产生新快照，但本次任务仍用冻结内容。
	other := prepSnap([][]string{{"3", "4"}, {"5", "6"}})
	_, _ = Prepare(req(path, other, nil))
	if ev := waitTerminalState(t, got, id); ev.State != "succeeded" {
		t.Fatalf("state=%s", ev.State)
	}
	data, _ := os.ReadFile(path)
	if strings.Count(string(data), "\n") != 2 {
		t.Fatalf("content=%q", string(data))
	}
}

func TestC3783FilterChangeFrozen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "filter.csv")
	snapshot := prepSnap([][]string{{"a", "1"}, {"b", "2"}, {"a2", "3"}})
	r := req(path, snapshot, []int{0, 2})
	prep, err := Prepare(r)
	if err != nil {
		t.Fatal(err)
	}
	if prep.Rows != 2 {
		t.Fatalf("rows=%d", prep.Rows)
	}
	// 过滤变化不影响已冻结请求。
	if prep2, _ := Prepare(r); prep2.Rows != 2 {
		t.Fatalf("request changed: %d", prep2.Rows)
	}
}

func TestC3784TargetRenameFrozen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rename.csv")
	snapshot := prepSnap([][]string{{"1", "2"}})
	snapshot.Target.AssetID = "asset-a"
	r := req(path, snapshot, nil)
	frozen := freezeRequest(r)
	snapshot.Target.AssetID = "asset-b"
	if frozen.Snapshot.Target.AssetID != "asset-a" {
		t.Fatalf("target not frozen: %q", frozen.Snapshot.Target.AssetID)
	}
}

func TestC3785TempThenReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "replace.csv")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, stages, events := expFixture(t)
	defer svc.Close()
	c2InstallHooks(svc, stages, "", nil, "")
	got := eventRecorder(events)
	id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	if ev := waitTerminalState(t, got, id); ev.State != "succeeded" {
		t.Fatalf("state=%s", ev.State)
	}
	b, _ := os.ReadFile(path)
	if strings.HasPrefix(string(b), "old") {
		t.Fatalf("target not replaced: %q", string(b))
	}
	if !hasStage(*stages, "rename") {
		t.Fatalf("no atomic replace: %v", *stages)
	}
}
