package export

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	coreview "opstool/internal/core/result"
)

func TestC4StartFreezesOrderAndColumns(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "frozen.csv")
	s := snap([][]string{
		{"a0", "b0", "c0"},
		{"a1", "b1", "c1"},
		{"a2", "b2", "c2"},
	}, core.Column{Name: "c0"}, core.Column{Name: "c1"}, core.Column{Name: "c2"})
	order := []int{2, 0}
	columns := []int{2, 0}

	events := core.NewDispatcher()
	started := make(chan struct{})
	release := make(chan struct{})
	terminal := make(chan core.Event, 1)
	var once sync.Once
	events.Subscribe(func(ev core.Event) {
		if ev.Kind != core.EventExport {
			return
		}
		if ev.State == "running" {
			once.Do(func() {
				close(started)
				<-release
			})
		}
		if isTerminalExport(ev.State) {
			terminal <- ev
		}
	})

	svc := NewService(events)
	id, err := svc.Start(context.Background(), Request{
		TargetPath: path, Snapshot: s, Order: order, Columns: columns, IncludeHeader: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("export did not reach the running gate")
	}
	order[0] = 1
	columns[0] = 1
	close(release)

	ev := waitC4Event(t, terminal, id)
	if ev.State != "succeeded" {
		t.Fatalf("export state = %s, err = %v", ev.State, ev.Err)
	}
	got := readC4CSV(t, path)
	want := [][]string{{"c2", "c0"}, {"c2", "a2"}, {"c0", "a0"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("frozen order/columns changed:\n got=%q\nwant=%q", got, want)
	}
	svc.Close()
}

func TestC4ViewIndicesDriveRealCSV(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "view.csv")
	s := snap([][]string{
		{"2", "a"},
		{"1", "b"},
		{"2", "c"},
		{"3", "d"},
	}, core.Column{Name: "n", TypeName: "int4"}, core.Column{Name: "label", TypeName: "text"})
	view := coreview.New(s)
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

	events := core.NewDispatcher()
	terminal := make(chan core.Event, 1)
	events.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventExport && isTerminalExport(ev.State) {
			terminal <- ev
		}
	})
	svc := NewService(events)
	id, err := svc.StartSync(context.Background(), Request{
		TargetPath: path, Snapshot: s, Order: order, Columns: []int{1, 0}, IncludeHeader: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ev := waitC4Event(t, terminal, id)
	if ev.State != "succeeded" {
		t.Fatalf("export state = %s, err = %v", ev.State, ev.Err)
	}
	got := readC4CSV(t, path)
	want := [][]string{{"label", "n"}, {"a", "2"}, {"c", "2"}, {"d", "3"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CSV does not match view order:\n got=%q\nwant=%q", got, want)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	outcome := ev.Payload.(*Outcome)
	if outcome.RowsWritten != 3 || outcome.Bytes != int64(len(data)) {
		t.Fatalf("outcome counts = %d rows, %d bytes; file bytes = %d", outcome.RowsWritten, outcome.Bytes, len(data))
	}
	if s.Rows[0][0].Text != "2" || s.Rows[1][0].Text != "1" || s.Rows[2][0].Text != "2" || s.Rows[3][0].Text != "3" {
		t.Fatalf("snapshot changed: %+v", s.Rows)
	}
	svc.Close()
}

func TestC4NilEmptyDuplicateAndColumnOrder(t *testing.T) {
	t.Run("nil means all", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "all.csv")
		s := snap([][]string{{"a", "1"}, {"b", "2"}}, core.Column{Name: "name"}, core.Column{Name: "n"})
		svc := NewService(core.NewDispatcher())
		if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: s, IncludeHeader: true}); err != nil {
			t.Fatal(err)
		}
		got := readC4CSV(t, path)
		want := [][]string{{"name", "n"}, {"a", "1"}, {"b", "2"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("nil projections = %q, want %q", got, want)
		}
		svc.Close()
	})

	t.Run("explicit empty order writes header only", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "empty-order.csv")
		s := snap([][]string{{"a", "1"}}, core.Column{Name: "name"}, core.Column{Name: "n"})
		svc := NewService(core.NewDispatcher())
		if _, err := svc.StartSync(context.Background(), Request{
			TargetPath: path, Snapshot: s, Order: []int{}, IncludeHeader: true,
		}); err != nil {
			t.Fatal(err)
		}
		got := readC4CSV(t, path)
		want := [][]string{{"name", "n"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("empty order = %q, want %q", got, want)
		}
		svc.Close()
	})

	t.Run("explicit empty columns writes zero-field records", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "empty-columns.csv")
		s := snap([][]string{{"a", "1"}, {"b", "2"}}, core.Column{Name: "name"}, core.Column{Name: "n"})
		svc := NewService(core.NewDispatcher())
		if _, err := svc.StartSync(context.Background(), Request{
			TargetPath: path, Snapshot: s, Columns: []int{}, IncludeHeader: true,
		}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(data[3:]), "\r\n\r\n\r\n"; got != want {
			t.Fatalf("zero-field records = %q, want %q", got, want)
		}
		svc.Close()
	})

	t.Run("duplicates and specified column order", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "duplicates.csv")
		s := snap([][]string{{"a", "1"}, {"b", "2"}, {"c", "3"}}, core.Column{Name: "name"}, core.Column{Name: "n"})
		svc := NewService(core.NewDispatcher())
		if _, err := svc.StartSync(context.Background(), Request{
			TargetPath: path, Snapshot: s, Order: []int{2, 2, 0}, Columns: []int{1, 0}, IncludeHeader: true,
		}); err != nil {
			t.Fatal(err)
		}
		got := readC4CSV(t, path)
		want := [][]string{{"n", "name"}, {"3", "c"}, {"3", "c"}, {"1", "a"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("duplicate/order projection = %q, want %q", got, want)
		}
		svc.Close()
	})
}

func TestC4InvalidIndicesKeepTargetAndCleanTemp(t *testing.T) {
	t.Run("sync invalid row", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "invalid.csv")
		s := snap([][]string{{"a"}}, core.Column{Name: "name"})
		svc := NewService(core.NewDispatcher())
		_, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: s, Order: []int{1}})
		if !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("invalid row error = %v", err)
		}
		assertC4NoTargetOrPart(t, dir, path)
		svc.Close()
	})

	t.Run("async invalid row", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "invalid.csv")
		s := snap([][]string{{"a"}}, core.Column{Name: "name"})
		events := core.NewDispatcher()
		terminal := make(chan core.Event, 1)
		events.Subscribe(func(ev core.Event) {
			if ev.Kind == core.EventExport && isTerminalExport(ev.State) {
				terminal <- ev
			}
		})
		svc := NewService(events)
		id, err := svc.Start(context.Background(), Request{TargetPath: path, Snapshot: s, Order: []int{-1}})
		if err != nil {
			t.Fatal(err)
		}
		ev := waitC4Event(t, terminal, id)
		if ev.State != "failed" || !core.IsKind(ev.Err, core.ErrInvalid) {
			t.Fatalf("invalid row terminal = %+v", ev)
		}
		assertC4NoTargetOrPart(t, dir, path)
		svc.Close()
	})

	t.Run("invalid column rejected before start", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "invalid-column.csv")
		s := snap([][]string{{"a"}}, core.Column{Name: "name"})
		svc := NewService(core.NewDispatcher())
		_, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: s, Columns: []int{1}})
		if !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("invalid column error = %v", err)
		}
		svc.Close()
	})
}

func readC4CSV(t *testing.T, path string) [][]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 3 || data[0] != 0xEF || data[1] != 0xBB || data[2] != 0xBF {
		t.Fatal("missing UTF-8 BOM")
	}
	reader := csv.NewReader(bytes.NewReader(data[3:]))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return records
}

func waitC4Event(t *testing.T, events <-chan core.Event, id core.TransferID) core.Event {
	t.Helper()
	select {
	case ev := <-events:
		if ev.ID != string(id) {
			t.Fatalf("event ID = %q, want %q", ev.ID, id)
		}
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for export terminal event")
		return core.Event{}
	}
}

func assertC4NoTargetOrPart(t *testing.T, dir, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("target exists after failure: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".part" {
			t.Fatalf("temporary file left after failure: %s", entry.Name())
		}
	}
}
