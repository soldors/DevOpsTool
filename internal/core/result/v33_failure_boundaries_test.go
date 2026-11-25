package result

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/export"
)

func TestV33C3491FailureBoundaries(t *testing.T) {
	t.Run("C3491", func(t *testing.T) {
		snapshot := buildSnapshot([][]string{{"3"}, {"1"}, {"2"}}, col("n", "int4"))
		before := v33CloneSnapshot(snapshot)
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 0}, {Column: 99}}); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("unknown sort column error = %v", err)
		}
		if err := view.Filter([]Filter{{Column: 0, Op: OpGt, Value: "0"}, {Column: -1, Op: OpEq, Value: "x"}}); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("unknown filter column error = %v", err)
		}
		if got, want := view.order, []int{0, 1, 2}; !reflect.DeepEqual(got, want) {
			t.Fatalf("invalid request changed view order: %v", got)
		}
		if !reflect.DeepEqual(snapshot, before) {
			t.Fatal("invalid request changed source snapshot")
		}
	})

	t.Run("C3492", func(t *testing.T) {
		oldSnapshot := buildSnapshot([][]string{{"3"}, {"1"}, {"2"}}, col("n", "int4"))
		oldSnapshot.RunID = core.NewRunID()
		oldBefore := v33CloneSnapshot(oldSnapshot)
		oldView := New(oldSnapshot)
		if err := oldView.Sort([]SortKey{{Column: 0}}); err != nil {
			t.Fatal(err)
		}
		oldOrder := v33ViewOrder(oldView)
		replacement := buildSnapshot([][]string{{"9"}}, col("n", "int4"))
		replacement.RunID = oldSnapshot.RunID
		replacementBefore := v33CloneSnapshot(replacement)

		dir := t.TempDir()
		path := filepath.Join(dir, "stale.csv")
		const original = "existing-target"
		if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
			t.Fatal(err)
		}
		service := export.NewService(core.NewDispatcher())
		if _, err := service.StartSync(context.Background(), export.Request{
			TargetPath: path, Snapshot: replacement, Order: oldOrder, IncludeHeader: true,
		}); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("stale source row error = %v", err)
		}
		service.Close()
		v33AssertNoPartFiles(t, dir)
		data, err := os.ReadFile(path)
		if err != nil || string(data) != original {
			t.Fatalf("stale source row changed target: data=%q err=%v", data, err)
		}
		if !reflect.DeepEqual(oldView.order, oldOrder) || !reflect.DeepEqual(oldSnapshot, oldBefore) || !reflect.DeepEqual(replacement, replacementBefore) {
			t.Fatal("stale source row changed an old view or snapshot")
		}
	})

	t.Run("C3493", func(t *testing.T) {
		snapshot := buildSnapshot([][]string{{"2"}, {"1"}}, col("n", "int4"))
		before := v33CloneSnapshot(snapshot)
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
			t.Fatal(err)
		}
		order := v33ViewOrder(view)
		dir := t.TempDir()
		path := filepath.Join(dir, "canceled.csv")
		const original = "keep-old-target"
		if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
			t.Fatal(err)
		}
		events := core.NewDispatcher()
		terminal := make(chan core.Event, 1)
		events.Subscribe(func(event core.Event) {
			if event.Kind == core.EventExport && (event.State == "succeeded" || event.State == "failed" || event.State == "canceled") {
				terminal <- event
			}
		})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		service := export.NewService(events)
		if _, err := service.StartSync(ctx, export.Request{
			TargetPath: path, Snapshot: snapshot, Order: order, IncludeHeader: true,
		}); !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("canceled view export error = %v", err)
		}
		service.Close()
		v33AssertNoPartFiles(t, dir)
		select {
		case event := <-terminal:
			if event.State != "canceled" || !core.IsKind(event.Err, core.ErrCanceled) {
				t.Fatalf("canceled view terminal = %+v", event)
			}
		default:
			t.Fatal("canceled view export published no terminal event")
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != original {
			t.Fatalf("canceled view changed target: data=%q err=%v", data, err)
		}
		if !reflect.DeepEqual(view.order, order) || !reflect.DeepEqual(snapshot, before) {
			t.Fatal("canceled view export changed its view or snapshot")
		}
	})

	t.Run("C3494", func(t *testing.T) {
		snapshot := v33PerformanceSnapshot(1000)
		before := v33CloneSnapshot(snapshot)
		expected := New(snapshot)
		if err := expected.Sort([]SortKey{{Column: 0}, {Column: 1, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		if err := expected.Filter([]Filter{{Column: 5, Op: OpGe, Value: "100"}, {Column: 5, Op: OpLt, Value: "900"}}); err != nil {
			t.Fatal(err)
		}
		want := v33ViewOrder(expected)
		const readers = 8
		errorsCh := make(chan error, readers)
		var wg sync.WaitGroup
		for reader := 0; reader < readers; reader++ {
			wg.Add(1)
			go func(reader int) {
				defer wg.Done()
				for iteration := 0; iteration < 10; iteration++ {
					view := New(snapshot)
					if err := view.Sort([]SortKey{{Column: 0}, {Column: 1, Desc: true}}); err != nil {
						errorsCh <- err
						return
					}
					if err := view.Filter([]Filter{{Column: 5, Op: OpGe, Value: "100"}, {Column: 5, Op: OpLt, Value: "900"}}); err != nil {
						errorsCh <- err
						return
					}
					if got := v33ViewOrder(view); !reflect.DeepEqual(got, want) {
						errorsCh <- fmt.Errorf("reader %d iteration %d order drift", reader, iteration)
						return
					}
					for _, row := range view.Page(0, 50) {
						if row.RowID != RowID(row.Index) {
							errorsCh <- fmt.Errorf("reader %d identity drift", reader)
							return
						}
					}
				}
			}(reader)
		}
		wg.Wait()
		close(errorsCh)
		for err := range errorsCh {
			t.Error(err)
		}
		if !reflect.DeepEqual(snapshot, before) {
			t.Fatal("concurrent snapshot reads changed source data")
		}
	})

	t.Run("C3495", func(t *testing.T) {
		snapshot := buildSnapshot([][]string{{"2"}, {"1"}}, col("n", "int4"))
		before := v33CloneSnapshot(snapshot)
		view := New(snapshot)
		if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
			t.Fatal(err)
		}
		order := v33ViewOrder(view)
		for _, bounds := range [][2]int{{0, 0}, {-5, 0}, {0, -1}, {view.Total(), 1}, {view.Total() + 5, 10}} {
			if page := view.Page(bounds[0], bounds[1]); len(page) != 0 {
				t.Fatalf("empty range %v returned %d rows", bounds, len(page))
			}
		}
		path := filepath.Join(t.TempDir(), "empty-range.csv")
		service := export.NewService(core.NewDispatcher())
		if _, err := service.StartSync(context.Background(), export.Request{
			TargetPath: path, Snapshot: snapshot, Order: []int{}, IncludeHeader: true,
		}); err != nil {
			t.Fatal(err)
		}
		service.Close()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) || string(data[3:]) != "n\r\n" {
			t.Fatalf("empty range export = %x", data)
		}
		if !reflect.DeepEqual(view.order, order) || !reflect.DeepEqual(snapshot, before) {
			t.Fatal("empty range changed its view or snapshot")
		}
	})
}

func v33ViewOrder(view *View) []int {
	return append([]int(nil), view.order...)
}

func v33CloneSnapshot(snapshot *core.ResultSnapshot) *core.ResultSnapshot {
	clone := *snapshot
	clone.Columns = append([]core.Column(nil), snapshot.Columns...)
	clone.Rows = make([]core.Row, len(snapshot.Rows))
	for i, row := range snapshot.Rows {
		clone.Rows[i] = append([]core.Cell(nil), row...)
	}
	return &clone
}

func v33AssertNoPartFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".part" {
			t.Fatalf("temporary export file remained: %s", entry.Name())
		}
	}
}
