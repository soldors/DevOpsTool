package export

import (
	"bytes"
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestPrepareAndStartRejectInvalidRowsBeforeIO(t *testing.T) {
	for _, order := range [][]int{{1}, {-1}} {
		t.Run(strings.Join(coreRunID(order), "_"), func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "out.csv")
			snapshot := prepSnap([][]string{{"1", "2"}})
			request := Request{TargetPath: path, Snapshot: snapshot, Order: order, IncludeHeader: true}
			if _, err := Prepare(request); err == nil || !core.IsKind(err, core.ErrInvalid) {
				t.Fatalf("Prepare accepted invalid row order %v: %v", order, err)
			}
			if _, err := NewService(core.NewDispatcher()).StartSync(context.Background(), request); !core.IsKind(err, core.ErrInvalid) {
				t.Fatalf("StartSync accepted invalid row order %v: %v", order, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Fatalf("invalid request created files: %v", entries)
			}
		})
	}
}

func TestPrepareAndStartShareExplicitEmptyColumns(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty-columns.csv")
	snapshot := prepSnap([][]string{{"1", "2"}})
	request := Request{TargetPath: path, Snapshot: snapshot, Columns: []int{}, IncludeHeader: true}
	preparation, err := Prepare(request)
	if err != nil {
		t.Fatal(err)
	}
	if len(preparation.Columns) != 0 {
		t.Fatalf("Prepare treated explicit empty columns as all columns: %v", preparation.Columns)
	}
	if _, err := NewService(core.NewDispatcher()).StartSync(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if got, want := string(data[3:]), "\r\n\r\n"; got != want {
		t.Fatalf("zero-column CSV = %q, want %q", got, want)
	}
}

func TestPrepareMatchesWrittenProjection(t *testing.T) {
	cols := []core.Column{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	cases := []struct {
		name          string
		snapshot      *core.ResultSnapshot
		order         []int
		columns       []int
		includeHeader bool
		wantColumns   []string
		wantRows      int
		wantRecords   [][]string
		wantBlank     int
		wantGuarded   int
		wantShort     bool
	}{
		{name: "zero rows", snapshot: &core.ResultSnapshot{Columns: cols}, includeHeader: true, wantColumns: []string{"a", "b", "c"}, wantRecords: [][]string{{"a", "b", "c"}}},
		{name: "empty filter", snapshot: &core.ResultSnapshot{Columns: cols, Rows: []core.Row{{{Value: "1", Text: "1"}}}}, order: []int{}, includeHeader: true, wantColumns: []string{"a", "b", "c"}, wantRecords: [][]string{{"a", "b", "c"}}},
		{name: "nil means all", snapshot: &core.ResultSnapshot{Columns: cols, Rows: []core.Row{{{Value: "1", Text: "1"}, {Value: "2", Text: "2"}, {Value: "3", Text: "3"}}}}, includeHeader: true, wantColumns: []string{"a", "b", "c"}, wantRows: 1, wantRecords: [][]string{{"a", "b", "c"}, {"1", "2", "3"}}},
		{name: "explicit empty columns", snapshot: &core.ResultSnapshot{Columns: cols, Rows: []core.Row{{{Value: "1", Text: "1"}}, {{Value: "2", Text: "2"}}}}, columns: []int{}, includeHeader: true, wantColumns: []string{}, wantRows: 2, wantBlank: 3},
		{name: "empty columns without header", snapshot: &core.ResultSnapshot{Columns: cols, Rows: []core.Row{{{Value: "1", Text: "1"}}, {{Value: "2", Text: "2"}}}}, columns: []int{}, wantColumns: []string{}, wantRows: 2, wantBlank: 2},
		{name: "duplicate names and reorder", snapshot: &core.ResultSnapshot{Columns: []core.Column{{Name: "dup"}, {Name: "dup"}, {Name: "z"}}, Rows: []core.Row{{{Value: "A", Text: "A"}, {Value: "B", Text: "B"}, {Value: "C", Text: "C"}}}}, columns: []int{2, 0, 1}, includeHeader: true, wantColumns: []string{"z", "dup", "dup"}, wantRows: 1, wantRecords: [][]string{{"z", "dup", "dup"}, {"C", "A", "B"}}},
		{name: "duplicate rows", snapshot: &core.ResultSnapshot{Columns: cols[:1], Rows: []core.Row{{{Value: "A", Text: "A"}}, {{Value: "B", Text: "B"}}}}, order: []int{1, 1, 0}, includeHeader: true, wantColumns: []string{"a"}, wantRows: 3, wantRecords: [][]string{{"a"}, {"B"}, {"B"}, {"A"}}},
		{name: "short row", snapshot: &core.ResultSnapshot{Columns: cols, Rows: []core.Row{{{Value: "x", Text: "x"}}}}, includeHeader: true, wantColumns: []string{"a", "b", "c"}, wantRows: 1, wantRecords: [][]string{{"a", "b", "c"}, {"x", "", ""}}, wantShort: true},
		{name: "null and empty", snapshot: &core.ResultSnapshot{Columns: cols[:2], Rows: []core.Row{{{Value: nil, Text: "ignored"}, {Value: "", Text: ""}}}}, includeHeader: true, wantColumns: []string{"a", "b"}, wantRows: 1, wantRecords: [][]string{{"a", "b"}, {"", ""}}},
		{name: "header and cell guards", snapshot: &core.ResultSnapshot{Columns: []core.Column{{Name: "=head"}, {Name: "value"}}, Rows: []core.Row{{{Value: "=cell", Text: "=cell"}, {Value: "@cmd", Text: "@cmd"}}}}, includeHeader: true, wantColumns: []string{"=head", "value"}, wantRows: 1, wantRecords: [][]string{{"'=head", "value"}, {"'=cell", "'@cmd"}}, wantGuarded: 3},
		{name: "unicode comma", snapshot: &core.ResultSnapshot{Columns: []core.Column{{Name: "名称"}, {Name: "备注"}}, Rows: []core.Row{{{Value: "中文", Text: "中文"}, {Value: "a,b", Text: "a,b"}}}}, includeHeader: true, wantColumns: []string{"名称", "备注"}, wantRows: 1, wantRecords: [][]string{{"名称", "备注"}, {"中文", "a,b"}}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "out.csv")
			request := Request{TargetPath: path, Snapshot: tt.snapshot, Order: tt.order, Columns: tt.columns, IncludeHeader: tt.includeHeader}
			preparation, err := Prepare(request)
			if err != nil {
				t.Fatal(err)
			}
			if preparation.Rows != tt.wantRows || preparation.Guarded != tt.wantGuarded || !reflect.DeepEqual(preparation.Columns, tt.wantColumns) {
				t.Fatalf("preparation mismatch: %+v", preparation)
			}
			if tt.wantShort && !hasProblem(preparation.Problems, "short-row") {
				t.Fatalf("short row not reported: %v", preparation.Problems)
			}
			svc := NewService(core.NewDispatcher())
			defer svc.Close()
			if _, err := svc.StartSync(context.Background(), request); err != nil {
				t.Fatal(err)
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if preparation.EstimatedBytes != int64(len(data)) {
				t.Fatalf("estimated bytes=%d actual=%d", preparation.EstimatedBytes, len(data))
			}
			if tt.wantBlank > 0 {
				if got, want := string(data[3:]), strings.Repeat(string([]byte{13, 10}), tt.wantBlank); got != want {
					t.Fatalf("blank CSV records=%q want=%q", got, want)
				}
				return
			}
			reader := csv.NewReader(bytes.NewReader(data[3:]))
			reader.FieldsPerRecord = -1
			records, readErr := reader.ReadAll()
			if readErr != nil {
				t.Fatal(readErr)
			}
			if !reflect.DeepEqual(records, tt.wantRecords) {
				t.Fatalf("CSV=%q want=%q", records, tt.wantRecords)
			}
		})
	}
}

func TestPrepareAndStartRejectInvalidColumnsBeforeIO(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	request := Request{TargetPath: path, Snapshot: prepSnap([][]string{{"1", "2"}}), Columns: []int{2}}
	if _, err := Prepare(request); err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("Prepare invalid column: %v", err)
	}
	if _, err := NewService(core.NewDispatcher()).StartSync(context.Background(), request); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("StartSync invalid column: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid column created files: %v", entries)
	}
}

func coreRunID(order []int) []string {
	out := make([]string, len(order))
	for i, value := range order {
		if value < 0 {
			out[i] = "negative"
		} else {
			out[i] = "positive"
		}
	}
	return out
}
