package export

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"opstool/internal/core"
	coreview "opstool/internal/core/result"
)

func TestNight30C8FrozenViewAndPreview(t *testing.T) {
	t.Run("view changes do not alter started export", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "frozen.csv")
		snapshot := snap([][]string{{"2", "a"}, {"1", "b"}, {"2", "c"}}, core.Column{Name: "n", TypeName: "int4"}, core.Column{Name: "label"})
		view := coreview.New(snapshot)
		if err := view.Sort([]coreview.SortKey{{Column: 0}}); err != nil {
			t.Fatal(err)
		}
		page := view.Rows()
		order := []int{page[0].Index, page[2].Index}
		columns := []int{1, 0}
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
				once.Do(func() { close(started); <-release })
			}
			if isTerminalExport(ev.State) {
				terminal <- ev
			}
		})
		svc := NewService(events)
		id, err := svc.Start(context.Background(), Request{TargetPath: path, Snapshot: snapshot, Order: order, Columns: columns, IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		c9WaitSignal(t, started, "frozen export")
		order[0], columns[0] = 2, 0
		if err := view.Filter([]coreview.Filter{{Column: 1, Op: coreview.OpEq, Value: "missing"}}); err != nil {
			t.Fatal(err)
		}
		if err := view.Sort([]coreview.SortKey{{Column: 0, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		close(release)
		ev := waitC4Event(t, terminal, id)
		if ev.State != "succeeded" {
			t.Fatalf("terminal = %+v", ev)
		}
		got := readC4CSV(t, path)
		want := [][]string{{"label", "n"}, {"b", "1"}, {"c", "2"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("frozen CSV = %q, want %q", got, want)
		}
		svc.Close()
	})

	t.Run("empty filtered view writes header only", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "empty.csv")
		snapshot := snap([][]string{{"1"}}, core.Column{Name: "n", TypeName: "int4"})
		view := coreview.New(snapshot)
		if err := view.Filter([]coreview.Filter{{Column: 0, Op: coreview.OpEq, Value: "2"}}); err != nil {
			t.Fatal(err)
		}
		svc := NewService(core.NewDispatcher())
		if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snapshot, Order: night30Order(view.Rows()), IncludeHeader: true}); err != nil {
			t.Fatal(err)
		}
		svc.Close()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if want := append([]byte{0xEF, 0xBB, 0xBF}, []byte("n\r\n")...); !bytes.Equal(data, want) {
			t.Fatalf("empty CSV bytes = %q, want %q", data, want)
		}
	})

	t.Run("truncated preview exports only frozen rows", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "preview.csv")
		rows := make([][]string, core.PreviewRowLimit)
		for i := range rows {
			rows[i] = []string{fmt.Sprintf("%d", i)}
		}
		snapshot := snap(rows, core.Column{Name: "n", TypeName: "int4"})
		snapshot.ReadRows = core.PreviewRowLimit
		snapshot.Truncated = true
		snapshot.Notice = "synthetic truncated preview"
		svc := NewService(core.NewDispatcher())
		if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true}); err != nil {
			t.Fatal(err)
		}
		svc.Close()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		if len(records) != core.PreviewRowLimit+1 || records[1][0] != "0" || records[core.PreviewRowLimit][0] != fmt.Sprintf("%d", core.PreviewRowLimit-1) {
			t.Fatalf("preview CSV boundary = %d records", len(records))
		}
	})
}

func night30Order(rows []coreview.PageRow) []int {
	order := make([]int, len(rows))
	for i, row := range rows {
		order[i] = row.Index
	}
	return order
}
