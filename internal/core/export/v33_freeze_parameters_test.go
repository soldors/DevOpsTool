package export

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"opstool/internal/core"
	coreview "opstool/internal/core/result"
)

func TestV33C3501FrozenParameters(t *testing.T) {
	t.Run("C3501", func(t *testing.T) {
		snapshot := snap([][]string{{"a", "1"}, {"b", "2"}, {"c", "3"}}, core.Column{Name: "id"}, core.Column{Name: "label"})
		order := []int{2, 0}
		columns := []int{1, 0}
		data, outcome := v33StartAndMutate(t, Request{TargetPath: filepath.Join(t.TempDir(), "new.csv"), Snapshot: snapshot, Order: order, Columns: columns, IncludeHeader: true}, func() {
			order[0], columns[0] = 1, 0
		})
		v33AssertRecords(t, data, [][]string{{"label", "id"}, {"3", "c"}, {"1", "a"}})
		v33AssertOutcome(t, outcome, 2, len(data))
	})
	t.Run("C3502", func(t *testing.T) {
		snapshot := snap([][]string{{"1", "a"}, {"2", "b"}, {"3", "c"}, {"2", "d"}}, core.Column{Name: "n"}, core.Column{Name: "label"})
		view := coreview.New(snapshot)
		if err := view.Filter([]coreview.Filter{{Column: 0, Op: coreview.OpGe, Value: "2"}}); err != nil {
			t.Fatal(err)
		}
		order := v33Order(view)
		columns := []int{1, 0}
		data, outcome := v33StartAndMutate(t, Request{TargetPath: filepath.Join(t.TempDir(), "filtered.csv"), Snapshot: snapshot, Order: order, Columns: columns, IncludeHeader: true}, func() {
			order[0], columns[0] = 0, 0
		})
		v33AssertRecords(t, data, [][]string{{"label", "n"}, {"b", "2"}, {"c", "3"}, {"d", "2"}})
		v33AssertOutcome(t, outcome, 3, len(data))
	})
	t.Run("C3503", func(t *testing.T) {
		snapshot := snap([][]string{{"2", "a"}, {"1", "b"}, {"2", "c"}, {"3", "d"}}, core.Column{Name: "n"}, core.Column{Name: "label"})
		view := coreview.New(snapshot)
		if err := view.Sort([]coreview.SortKey{{Column: 0, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		order := v33Order(view)
		columns := []int{0, 1}
		data, outcome := v33StartAndMutate(t, Request{TargetPath: filepath.Join(t.TempDir(), "sorted.csv"), Snapshot: snapshot, Order: order, Columns: columns, IncludeHeader: true}, func() {
			order[0], columns[0] = 1, 1
		})
		v33AssertRecords(t, data, [][]string{{"n", "label"}, {"3", "d"}, {"2", "a"}, {"2", "c"}, {"1", "b"}})
		v33AssertOutcome(t, outcome, 4, len(data))
	})
	t.Run("C3504", func(t *testing.T) {
		snapshot := snap([][]string{{"a"}, {"b"}}, core.Column{Name: "value"})
		order := []int{}
		data, outcome := v33StartAndMutate(t, Request{TargetPath: filepath.Join(t.TempDir(), "empty.csv"), Snapshot: snapshot, Order: order, IncludeHeader: true}, func() {
			order = append(order, 0)
		})
		v33AssertRecords(t, data, [][]string{{"value"}})
		v33AssertOutcome(t, outcome, 0, len(data))
	})
	t.Run("C3505", func(t *testing.T) {
		snapshot := snap([][]string{{"a"}, {"b"}, {"c"}}, core.Column{Name: "value"})
		snapshot.ReadRows = 5
		snapshot.Truncated = true
		order := []int{2, 0, 1}
		columns := []int{0}
		data, outcome := v33StartAndMutate(t, Request{TargetPath: filepath.Join(t.TempDir(), "truncated.csv"), Snapshot: snapshot, Order: order, Columns: columns, IncludeHeader: true}, func() {
			order[0], columns[0] = 1, 1
		})
		v33AssertRecords(t, data, [][]string{{"value"}, {"c"}, {"a"}, {"b"}})
		v33AssertOutcome(t, outcome, 3, len(data))
		if !snapshot.Truncated || snapshot.ReadRows != 5 || len(snapshot.Rows) != 3 {
			t.Fatalf("truncated snapshot metadata changed: %+v", snapshot)
		}
	})
}

func v33StartAndMutate(t *testing.T, req Request, mutate func()) ([]byte, *Outcome) {
	t.Helper()
	service, events := c9NewService()
	id, err := service.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	mutate()
	event := c9WaitTerminal(t, events, id)
	service.Close()
	if event.State != "succeeded" {
		t.Fatalf("export terminal = %+v", event)
	}
	outcome := c9Outcome(t, event)
	if outcome.TransferID != id || outcome.Path != req.TargetPath {
		t.Fatalf("task identity = %+v, want id=%s path=%s", outcome, id, req.TargetPath)
	}
	data, err := os.ReadFile(req.TargetPath)
	if err != nil {
		t.Fatal(err)
	}
	return data, outcome
}

func v33Order(view *coreview.View) []int {
	rows := view.Rows()
	order := make([]int, len(rows))
	for i, row := range rows {
		order[i] = row.Index
	}
	return order
}

func v33AssertRecords(t *testing.T, data []byte, want [][]string) {
	t.Helper()
	got, err := c8ReadRecords(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("records = %q, want %q", got, want)
	}
}

func v33AssertOutcome(t *testing.T, outcome *Outcome, rows int64, byteCount int) {
	t.Helper()
	if outcome.RowsWritten != rows || outcome.Bytes != int64(byteCount) {
		t.Fatalf("outcome = %+v, want rows=%d bytes=%d", outcome, rows, byteCount)
	}
}
