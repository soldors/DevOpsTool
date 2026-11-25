package result

import (
	"bytes"
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/export"
)

func v33Export(t *testing.T, snapshot *core.ResultSnapshot, columns []int, order []int) ([]byte, [][]string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "projection.csv")
	service := export.NewService(core.NewDispatcher())
	if _, err := service.StartSync(context.Background(), export.Request{TargetPath: path, Snapshot: snapshot, Columns: columns, Order: order, IncludeHeader: true}); err != nil {
		t.Fatal(err)
	}
	service.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 3 || !bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
		t.Fatalf("missing UTF-8 BOM: %x", data)
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return data, records
}

func TestV33C3476Projection(t *testing.T) {
	snapshot := &core.ResultSnapshot{
		Columns: []core.Column{{Name: "hidden"}, {Name: "shown"}, {Name: "last"}},
		Rows:    []core.Row{{{Value: "h", Text: "h"}, {Value: "s", Text: "s"}, {Value: "l", Text: "l"}}},
	}
	t.Run("C3476", func(t *testing.T) {
		_, records := v33Export(t, snapshot, []int{1}, []int{0})
		want := [][]string{{"shown"}, {"s"}}
		if !reflect.DeepEqual(records, want) {
			t.Fatalf("hidden-column projection = %q, want %q", records, want)
		}
	})
	t.Run("C3477", func(t *testing.T) {
		data, _ := v33Export(t, snapshot, []int{}, []int{0})
		if string(data[3:]) != "\r\n\r\n" {
			t.Fatalf("zero-column record bytes = %q", data[3:])
		}
	})
	t.Run("C3478", func(t *testing.T) {
		duplicate := &core.ResultSnapshot{
			Columns: []core.Column{{Name: "dup"}, {Name: "dup"}},
			Rows:    []core.Row{{{Value: "a", Text: "a"}, {Value: "b", Text: "b"}}},
		}
		_, records := v33Export(t, duplicate, []int{1, 0, 1}, []int{0})
		want := [][]string{{"dup", "dup", "dup"}, {"b", "a", "b"}}
		if !reflect.DeepEqual(records, want) {
			t.Fatalf("duplicate-field projection = %q, want %q", records, want)
		}
	})
	t.Run("C3479", func(t *testing.T) {
		_, records := v33Export(t, snapshot, nil, []int{0})
		want := [][]string{{"hidden", "shown", "last"}, {"h", "s", "l"}}
		if !reflect.DeepEqual(records, want) {
			t.Fatalf("metadata order = %q, want %q", records, want)
		}
	})
	t.Run("C3480", func(t *testing.T) {
		formula := &core.ResultSnapshot{
			Columns: []core.Column{{Name: "value"}},
			Rows:    []core.Row{{{Value: "=1+1", Text: "=1+1"}}, {{Value: "-9007199254740993", Text: "-9007199254740993"}}},
		}
		_, records := v33Export(t, formula, nil, []int{0, 1})
		want := [][]string{{"value"}, {"'=1+1"}, {"-9007199254740993"}}
		if !reflect.DeepEqual(records, want) || formula.Rows[0][0].Text != "=1+1" || formula.Rows[1][0].Text != "-9007199254740993" {
			t.Fatalf("formula projection = %q source=%+v", records, formula.Rows)
		}
	})
}
