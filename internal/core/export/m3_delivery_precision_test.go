package export_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/export"
	"opstool/internal/core/result"
)

func TestM3PrecisionProjectionSurvivesFrozenCSV(t *testing.T) {
	large := strings.Repeat("大", 70000) + ",\"尾\"\n"
	snapshot := &core.ResultSnapshot{
		RunID:  "run-precision",
		Target: core.Target{AssetID: "asset-precision"},
		Columns: []core.Column{
			{Name: "id", TypeName: "int8"},
			{Name: "amount", TypeName: "numeric"},
			{Name: "instant", TypeName: "timestamptz"},
			{Name: "version", TypeName: "rowversion"},
			{Name: "label", TypeName: "text"},
			{Name: "payload", TypeName: "text"},
			{Name: "nullable", TypeName: "text"},
		},
		Rows: []core.Row{
			{
				{Value: int64(9007199254740993), Text: "9007199254740993"},
				{Value: "0.10000000000000001", Text: "0.10000000000000001"},
				{Value: "2024-01-01T00:30:00+01:00", Text: "2024-01-01T00:30:00+01:00"},
				{Value: []byte{0x00, 0x01, 0xFE, 0xFF}, Text: "0001FEFF"},
				{Value: "甲,\"引号\"\n下一行", Text: "甲,\"引号\"\n下一行"},
				{Value: large, Text: large},
				{Value: nil, Text: ""},
			},
			{
				{Value: int64(9007199254740992), Text: "9007199254740992"},
				{Value: "1.00", Text: "1.00"},
				{Value: "2023-12-31T23:30:00Z", Text: "2023-12-31T23:30:00Z"},
				{Value: []byte{0x10, 0x20}, Text: "1020"},
				{Value: "=SUM(A1:A2)", Text: "=SUM(A1:A2)"},
				{Value: "plain", Text: "plain"},
				{Value: "", Text: ""},
			},
			{
				{Value: int64(9007199254740994), Text: "9007199254740994"},
				{Value: "-0.00000000000000001", Text: "-0.00000000000000001"},
				{Value: "2024-01-01T07:30:00+08:00", Text: "2024-01-01T07:30:00+08:00"},
				{Value: []byte{0xAA, 0xBB}, Text: "AABB"},
				{Value: "+中文", Text: "+中文"},
				{Value: strings.Repeat("x", 131072), Text: strings.Repeat("x", 131072)},
				{Value: nil, Text: ""},
			},
			{
				{Value: nil, Text: ""},
				{Value: nil, Text: ""},
				{Value: nil, Text: ""},
				{Value: nil, Text: ""},
				{Value: "null", Text: "null"},
				{Value: "", Text: ""},
				{Value: nil, Text: ""},
			},
		},
		ReadRows: 4,
	}
	view := result.New(snapshot)
	if err := view.Filter([]result.Filter{{Column: 2, Op: result.OpEq, Value: "2023-12-31T23:30:00Z"}}); err != nil {
		t.Fatal(err)
	}
	if got := m3Indices(view.Rows()); !reflect.DeepEqual(got, []int{0, 1, 2}) {
		t.Fatalf("zoned-time equality rows = %v", got)
	}
	if err := view.Sort([]result.SortKey{{Column: 2}, {Column: 1}}); err != nil {
		t.Fatal(err)
	}
	if got := m3Indices(view.Rows()); !reflect.DeepEqual(got, []int{2, 0, 1}) {
		t.Fatalf("exact decimal sort rows = %v", got)
	}

	frozen, err := export.Freeze(export.Request{
		TargetPath:    filepath.Join(t.TempDir(), "precision.csv"),
		Snapshot:      snapshot,
		Order:         view.Order(),
		Columns:       []int{4, 1, 0, 2, 3, 5, 6},
		IncludeHeader: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	prep, err := frozen.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	overview := frozen.Overview()
	if prep.Rows != 3 || overview.LoadedRows != 3 || overview.Columns != 7 || prep.Guarded != 2 {
		t.Fatalf("projection mismatch: prep=%+v overview=%+v", prep, overview)
	}
	if overview.Truncated {
		t.Fatal("untruncated source reported truncation")
	}
	if stats := overview.ColumnStats[1]; stats.Numeric != 3 || stats.Nulls != 0 {
		t.Fatalf("numeric stats = %+v", stats)
	}
	if stats := overview.ColumnStats[6]; stats.Nulls != 2 || stats.Empty != 1 {
		t.Fatalf("NULL/empty stats = %+v", stats)
	}

	svc := export.NewService(core.NewDispatcher())
	defer svc.Close()
	if _, err := svc.StartSyncFrozen(context.Background(), frozen); err != nil {
		t.Fatal(err)
	}
	data, readErr := os.ReadFile(frozen.TargetPath())
	if readErr != nil {
		t.Fatal(readErr)
	}
	if prep.EstimatedBytes != int64(len(data)) {
		t.Fatalf("estimated bytes = %d, actual = %d", prep.EstimatedBytes, len(data))
	}
	records, csvErr := m3ReadCSV(data)
	if csvErr != nil {
		t.Fatal(csvErr)
	}
	want := [][]string{
		{"label", "amount", "id", "instant", "version", "payload", "nullable"},
		{"'+中文", "-0.00000000000000001", "9007199254740994", "2024-01-01T07:30:00+08:00", "AABB", strings.Repeat("x", 131072), ""},
		{"甲,\"引号\"\n下一行", "0.10000000000000001", "9007199254740993", "2024-01-01T00:30:00+01:00", "0001FEFF", large, ""},
		{"'=SUM(A1:A2)", "1.00", "9007199254740992", "2023-12-31T23:30:00Z", "1020", "plain", ""},
	}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("CSV records differ: got %d records, want %d", len(records), len(want))
	}
}

func TestM3SourceTruncationIsDistinctFromVisibleFilter(t *testing.T) {
	snapshot := m3TruncatedSnapshot()
	view := result.New(snapshot)
	if err := view.Filter([]result.Filter{{Column: 0, Op: result.OpGt, Value: "95"}}); err != nil {
		t.Fatal(err)
	}
	frozen, err := export.Freeze(export.Request{
		TargetPath:    filepath.Join(t.TempDir(), "filtered.csv"),
		Snapshot:      snapshot,
		Order:         view.Order(),
		IncludeHeader: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	prep, err := frozen.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	overview := frozen.Overview()
	if prep.Rows != 4 || overview.LoadedRows != 4 || !prep.Truncated || !overview.Truncated || !frozen.Truncated() {
		t.Fatalf("filtered truncation mismatch: prep=%+v overview=%+v", prep, overview)
	}

	empty, err := export.Freeze(export.Request{
		TargetPath:    filepath.Join(t.TempDir(), "empty.csv"),
		Snapshot:      snapshot,
		Order:         []int{},
		IncludeHeader: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	emptyPrep, err := empty.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	if emptyPrep.Rows != 0 || empty.Overview().LoadedRows != 0 || !emptyPrep.Truncated {
		t.Fatalf("empty visible projection lost source truncation: prep=%+v overview=%+v", emptyPrep, empty.Overview())
	}

	snapshot.Truncated = false
	untruncated, err := export.Freeze(export.Request{TargetPath: filepath.Join(t.TempDir(), "untruncated.csv"), Snapshot: snapshot, Order: view.Order()})
	if err != nil {
		t.Fatal(err)
	}
	if untruncated.Truncated() || untruncated.Overview().Truncated {
		t.Fatal("user filter was reported as source truncation")
	}
}

func TestM3SortTiesKeepStableRowIdentity(t *testing.T) {
	snapshot := &core.ResultSnapshot{
		Columns: []core.Column{{Name: "amount", TypeName: "numeric"}, {Name: "label", TypeName: "text"}},
		Rows: []core.Row{
			{{Value: "1.0", Text: "1.0"}, {Value: "first", Text: "first"}},
			{{Value: "1.00", Text: "1.00"}, {Value: "second", Text: "second"}},
			{{Value: "1", Text: "1"}, {Value: "third", Text: "third"}},
		},
	}
	view := result.New(snapshot)
	if err := view.Sort([]result.SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	rows := view.Rows()
	for i, row := range rows {
		if row.Index != i || row.RowID != result.RowID(i) {
			t.Fatalf("stable tie identity changed at %d: %+v", i, row)
		}
	}
}

func m3TruncatedSnapshot() *core.ResultSnapshot {
	rows := make([]core.Row, 100)
	for i := range rows {
		rows[i] = core.Row{{Value: int64(i), Text: string(rune('0'+i/10)) + string(rune('0'+i%10))}}
	}
	return &core.ResultSnapshot{
		RunID:     "run-truncated",
		Columns:   []core.Column{{Name: "id", TypeName: "int8"}},
		Rows:      rows,
		ReadRows:  250,
		Truncated: true,
		Notice:    "preview limit",
	}
}

func m3Indices(rows []result.PageRow) []int {
	out := make([]int, len(rows))
	for i, row := range rows {
		out[i] = row.Index
	}
	return out
}

func m3ReadCSV(data []byte) ([][]string, error) {
	if len(data) < 3 || !bytes.Equal(data[:3], []byte{0xEF, 0xBB, 0xBF}) {
		return nil, fmt.Errorf("missing UTF-8 BOM")
	}
	reader := csv.NewReader(bytes.NewReader(data[3:]))
	reader.FieldsPerRecord = -1
	return reader.ReadAll()
}
