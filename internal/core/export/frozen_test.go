package export

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	coreview "opstool/internal/core/result"
)

func TestFrozenExportOwnsSnapshotAndProjection(t *testing.T) {
	raw := []byte{1, 2, 3}
	snapshot := &core.ResultSnapshot{
		RunID: "run-old", Target: core.Target{AssetID: "asset-old", Driver: core.DriverMSSQL}, Truncated: true,
		Columns: []core.Column{{Name: "raw", TypeName: "varbinary"}, {Name: "label", TypeName: "nvarchar"}},
		Rows:    []core.Row{{{Value: raw, Text: "0x010203"}, {Value: "before", Text: "before"}}, {{Value: []byte{4}, Text: "0x04"}, {Value: "second", Text: "second"}}},
	}
	order := []int{1, 0}
	columns := []int{1, 0}
	request := Request{TargetPath: filepath.Join(t.TempDir(), "frozen.csv"), Snapshot: snapshot, Order: order, Columns: columns, IncludeHeader: true}
	frozen, err := Freeze(request)
	if err != nil {
		t.Fatal(err)
	}
	beforePrep, err := frozen.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	beforeOverview := frozen.Overview()

	snapshot.RunID = "run-new"
	snapshot.Target.AssetID = "asset-new"
	snapshot.Truncated = false
	snapshot.Columns[0].Name = "changed"
	snapshot.Rows[0][0].Text = "changed"
	snapshot.Rows[0][1].Text = "changed"
	raw[0] = 9
	snapshot.Rows = append(snapshot.Rows, core.Row{{Value: []byte{5}, Text: "0x05"}, {Value: "third", Text: "third"}})
	order[0], order[1] = order[1], order[0]
	columns[0], columns[1] = columns[1], columns[0]
	request.IncludeHeader = false

	afterPrep, err := frozen.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforePrep, afterPrep) || !reflect.DeepEqual(beforeOverview, frozen.Overview()) {
		t.Fatalf("frozen confirmation changed: prep=%+v/%+v overview=%+v/%+v", beforePrep, afterPrep, beforeOverview, frozen.Overview())
	}
	if frozen.RunID() != "run-old" || frozen.Target().AssetID != "asset-old" || !frozen.Truncated() || !frozen.IncludeHeader() {
		t.Fatalf("frozen metadata changed: run=%s target=%+v truncated=%v header=%v", frozen.RunID(), frozen.Target(), frozen.Truncated(), frozen.IncludeHeader())
	}
	clonedRaw, ok := frozen.request.Snapshot.Rows[0][0].Value.([]byte)
	if !ok || !reflect.DeepEqual(clonedRaw, []byte{1, 2, 3}) {
		t.Fatalf("mutable binary value was not cloned: %#v", frozen.request.Snapshot.Rows[0][0].Value)
	}

	svc := NewService(core.NewDispatcher())
	defer svc.Close()
	if _, err := svc.StartSyncFrozen(context.Background(), frozen); err != nil {
		t.Fatal(err)
	}
	got := readC4CSV(t, request.TargetPath)
	want := [][]string{{"label", "raw"}, {"second", "0x04"}, {"before", "0x010203"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("frozen CSV=%q want=%q", got, want)
	}
}

func TestFrozenProjectionDrivesPrepareOverviewAndBothWriters(t *testing.T) {
	snapshot := &core.ResultSnapshot{RunID: "run-view", Target: core.Target{AssetID: "asset-view"}, Truncated: true,
		Columns: []core.Column{{Name: "n", TypeName: "bigint"}, {Name: "label", TypeName: "text"}, {Name: "hidden", TypeName: "text"}},
		Rows:    []core.Row{{{Value: int64(2), Text: "2"}, {Value: "b", Text: "b"}, {Value: "x", Text: "x"}}, {{Value: int64(1), Text: "1"}, {Value: "a", Text: "a"}, {Value: "y", Text: "y"}}, {{Value: int64(10), Text: "10"}, {Value: "c", Text: "c"}, {Value: "z", Text: "z"}}},
	}
	view := coreview.New(snapshot)
	if err := view.Sort([]coreview.SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]coreview.Filter{{Column: 0, Op: coreview.OpGe, Value: "2"}}); err != nil {
		t.Fatal(err)
	}
	rows := view.Rows()
	order := make([]int, len(rows))
	for i, row := range rows {
		order[i] = row.Index
	}
	path := filepath.Join(t.TempDir(), "view.csv")
	frozen, err := Freeze(Request{TargetPath: path, Snapshot: snapshot, Order: order, Columns: []int{1, 0}, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	preparation, err := frozen.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	overview := frozen.Overview()
	if preparation.Rows != 2 || overview.LoadedRows != 2 || overview.Columns != 2 || overview.ColumnStats[0].Name != "label" || !overview.Truncated {
		t.Fatalf("frozen projection mismatch: prep=%+v overview=%+v", preparation, overview)
	}

	view.Reset()
	if err := view.Filter([]coreview.Filter{{Column: 0, Op: coreview.OpEq, Value: "1"}}); err != nil {
		t.Fatal(err)
	}
	snapshot.RunID = "run-new-tab"
	snapshot.Rows[0][1].Text = "changed"

	events := core.NewDispatcher()
	gotEvents := eventRecorder(events)
	svc := NewService(events)
	defer svc.Close()
	id, startErr := svc.StartSyncFrozen(context.Background(), frozen)
	if startErr != nil {
		t.Fatal(startErr)
	}
	terminal := waitTerminalState(t, gotEvents, id)
	outcome := terminal.Payload.(*Outcome)
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if terminal.State != "succeeded" || outcome.RowsWritten != int64(preparation.Rows) || outcome.Bytes != preparation.EstimatedBytes || outcome.Bytes != int64(len(data)) {
		t.Fatalf("sync frozen outcome=%+v prep=%+v bytes=%d", outcome, preparation, len(data))
	}
	records := readC4CSV(t, path)
	want := [][]string{{"label", "n"}, {"b", "2"}, {"c", "10"}}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("sync frozen CSV=%q want=%q", records, want)
	}

	asyncID, startErr := svc.StartFrozen(context.Background(), frozen)
	if startErr != nil {
		t.Fatal(startErr)
	}
	asyncTerminal := waitTerminalState(t, gotEvents, asyncID)
	if asyncTerminal.State != "succeeded" || asyncTerminal.Payload.(*Outcome).RowsWritten != outcome.RowsWritten {
		t.Fatalf("async frozen terminal=%+v", asyncTerminal)
	}
	if frozenTerminalCount(gotEvents(), id) != 1 || frozenTerminalCount(gotEvents(), asyncID) != 1 {
		t.Fatalf("frozen TransferID terminal count mismatch: %+v", gotEvents())
	}
}

func TestFrozenCancelKeepsOldTargetAndOneTerminal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "keep.csv")
	if err := os.WriteFile(path, []byte("old-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	rows := make([]core.Row, 5000)
	for i := range rows {
		rows[i] = core.Row{{Value: "value", Text: "value"}}
	}
	frozen, err := Freeze(Request{TargetPath: path, Snapshot: &core.ResultSnapshot{Columns: []core.Column{{Name: "v"}}, Rows: rows}, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	gotEvents := eventRecorder(events)
	svc := NewService(events)
	defer svc.Close()
	syncEntered := make(chan struct{})
	releaseSync := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseSync) }) }
	defer release()
	svc.syncFile = func(*os.File) error {
		close(syncEntered)
		<-releaseSync
		return nil
	}
	id, startErr := svc.StartFrozen(context.Background(), frozen)
	if startErr != nil {
		t.Fatal(startErr)
	}
	select {
	case <-syncEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("frozen export did not reach sync")
	}
	svc.Cancel(id)
	release()
	terminal := waitTerminalState(t, gotEvents, id)
	if terminal.State != "canceled" || frozenTerminalCount(gotEvents(), id) != 1 {
		t.Fatalf("frozen cancellation terminal=%+v", terminal)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil || string(data) != "old-content" {
		t.Fatalf("cancel changed old target: %q err=%v", data, readErr)
	}
	entries, readDirErr := os.ReadDir(dir)
	if readDirErr != nil {
		t.Fatal(readDirErr)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".part") {
			t.Fatalf("cancel left temporary file: %s", entry.Name())
		}
	}
}

func TestFrozenPrepareIsAdvisoryAndRetryReusesProjection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "retry.csv")
	if err := os.WriteFile(path, []byte("old-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	frozen, err := Freeze(Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "v"}), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	preparation, err := frozen.Prepare()
	if err != nil || !preparation.TargetExists || preparation.TargetSize != int64(len("old-content")) {
		t.Fatalf("advisory preparation=%+v err=%v", preparation, err)
	}
	events := core.NewDispatcher()
	gotEvents := eventRecorder(events)
	svc := NewService(events)
	defer svc.Close()
	originalReplace := svc.replaceFile
	svc.replaceFile = func(string, string) error { return errors.New("injected commit failure") }
	firstID, startErr := svc.StartFrozen(context.Background(), frozen)
	if startErr != nil {
		t.Fatal(startErr)
	}
	first := waitTerminalState(t, gotEvents, firstID)
	if first.State != "failed" || !core.IsKind(first.Err, core.ErrStorage) {
		t.Fatalf("first frozen terminal=%+v", first)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil || string(data) != "old-content" {
		t.Fatalf("failed commit changed old target: %q err=%v", data, readErr)
	}
	svc.replaceFile = originalReplace
	secondID, startErr := svc.StartFrozen(context.Background(), frozen)
	if startErr != nil {
		t.Fatal(startErr)
	}
	second := waitTerminalState(t, gotEvents, secondID)
	if second.State != "succeeded" || firstID == secondID {
		t.Fatalf("retry frozen terminal=%+v first=%s second=%s", second, firstID, secondID)
	}
	if frozenTerminalCount(gotEvents(), firstID) != 1 || frozenTerminalCount(gotEvents(), secondID) != 1 {
		t.Fatalf("retry TransferID terminal count mismatch: %+v", gotEvents())
	}
	records := readC4CSV(t, path)
	if !reflect.DeepEqual(records, [][]string{{"v"}, {"new"}}) {
		t.Fatalf("retry CSV=%q", records)
	}
}

func TestFrozenExplicitEmptyProjection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.csv")
	frozen, err := Freeze(Request{TargetPath: path, Snapshot: prepSnap([][]string{{"1", "2"}}), Order: []int{}, Columns: []int{}, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	preparation, err := frozen.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	overview := frozen.Overview()
	if preparation.Rows != 0 || len(preparation.Columns) != 0 || overview.LoadedRows != 0 || overview.Columns != 0 {
		t.Fatalf("empty frozen projection: prep=%+v overview=%+v", preparation, overview)
	}
	svc := NewService(core.NewDispatcher())
	defer svc.Close()
	if _, err := svc.StartSyncFrozen(context.Background(), frozen); err != nil {
		t.Fatal(err)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if got, want := string(data[3:]), string([]byte{13, 10}); got != want {
		t.Fatalf("empty frozen CSV=%q want=%q", got, want)
	}
}

func TestZeroValueFrozenExportRejectedBeforeIO(t *testing.T) {
	dir := t.TempDir()
	frozen := new(FrozenExport)
	frozen.request.TargetPath = filepath.Join(dir, "zero.csv")
	if _, err := frozen.Prepare(); err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("zero frozen Prepare error = %v", err)
	}
	if frozen.Rows() != 0 || frozen.Columns() != nil || frozen.RunID() != "" || frozen.Target().AssetID != "" || frozen.Truncated() {
		t.Fatal("zero frozen accessors returned nonzero data")
	}
	svc := NewService(core.NewDispatcher())
	defer svc.Close()
	if _, err := svc.StartFrozen(context.Background(), frozen); err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("zero frozen StartFrozen error = %v", err)
	}
	if _, err := svc.StartSyncFrozen(context.Background(), frozen); err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("zero frozen StartSyncFrozen error = %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("zero frozen export performed file IO: %v", entries)
	}
}

func frozenTerminalCount(events []core.Event, id core.TransferID) int {
	count := 0
	for _, event := range events {
		if event.ID == string(id) && isTerminalExport(event.State) {
			count++
		}
	}
	return count
}
