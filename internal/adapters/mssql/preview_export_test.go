package mssql

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/csv"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/export"
	"opstool/internal/core/result"
)

func TestPreviewFilterViewExportBytes(t *testing.T) {
	connector := &previewConnector{
		permission: []driver.Value{int64(42), "U", true},
		columns:    []string{"id", "amount", "label", "nullable", "empty"},
		types:      []string{"bigint", "decimal", "nvarchar", "nvarchar", "nvarchar"},
		values: [][]driver.Value{
			{int64(2), []byte("10.50"), `keep, "quoted"`, nil, ""},
			{int64(1), []byte("2.00"), "drop", "value", ""},
			{int64(3), []byte("-1.00"), "=keep\nline", "NULL", ""},
		},
	}
	req := previewRequest()
	req.Limit = 10
	snapshot, err := previewAdapter(connector).RunObjectPreview(context.Background(), previewTarget(), nil, req)
	if err != nil {
		t.Fatal(err)
	}
	view := result.New(snapshot)
	if err := view.Sort([]result.SortKey{{Column: 0, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]result.Filter{{Column: 2, Op: result.OpContains, Value: "keep"}}); err != nil {
		t.Fatal(err)
	}
	rows := view.Rows()
	if len(rows) != 2 || rows[0].Index != 2 || rows[1].Index != 0 || rows[0].RowID != "r2" {
		t.Fatalf("filtered view lost snapshot identity: %+v", rows)
	}
	path := filepath.Join(t.TempDir(), "preview.csv")
	exporter := export.NewService(core.NewDispatcher())
	defer exporter.Close()
	if _, err := exporter.StartSync(context.Background(), export.Request{TargetPath: path, Snapshot: snapshot,
		Order: []int{rows[0].Index, rows[1].Index}, IncludeHeader: true}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("missing UTF-8 BOM: %x", data)
	}
	text := string(data[3:])
	want := "id,amount,label,nullable,empty\r\n" +
		"3,-1.00,\"'=keep\nline\",NULL,\r\n" +
		"2,10.50,\"keep, \"\"quoted\"\"\",,\r\n"
	if text != want {
		t.Fatalf("CSV bytes changed:\n got %q\nwant %q", text, want)
	}
	reader := csv.NewReader(bytes.NewReader(data[3:]))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	wantRecords := [][]string{
		{"id", "amount", "label", "nullable", "empty"},
		{"3", "-1.00", "'=keep\nline", "NULL", ""},
		{"2", "10.50", `keep, "quoted"`, "", ""},
	}
	if !reflect.DeepEqual(records, wantRecords) {
		t.Fatalf("independent CSV readback: %#v", records)
	}
	if snapshot.Rows[0][1].Text != "10.50" || snapshot.Rows[2][2].Text != "=keep\nline" {
		t.Fatalf("export mutated frozen snapshot: %+v", snapshot.Rows)
	}
}

func TestPreviewBudgetExportUsesProjectedText(t *testing.T) {
	metadata := []previewColumn{{Name: "text", TypeName: "nvarchar", MaxLength: -1, ID: 1}, {Name: "raw", TypeName: "varbinary", MaxLength: -1, ID: 2}}
	_, budgets := buildObjectPreviewProjection(metadata)
	prefix := strings.Repeat("x", budgets[0].Limit)
	binary := bytes.Repeat([]byte{0xAB}, budgets[1].Limit)
	connector := &previewConnector{permission: []driver.Value{int64(42), "U", true}, metadata: metadata,
		columns: []string{"text", "raw", "__opstool_trunc_0", "__opstool_trunc_1"}, types: []string{"nvarchar", "varbinary", "bit", "bit"},
		values: [][]driver.Value{{prefix, binary, true, true}}}
	snapshot, err := previewAdapter(connector).RunObjectPreview(context.Background(), previewTarget(), nil, previewRequest())
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Truncated || !strings.Contains(snapshot.Notice, "字段截断") {
		t.Fatalf("missing projected truncation notice: %q", snapshot.Notice)
	}
	path := filepath.Join(t.TempDir(), "budget.csv")
	exporter := export.NewService(core.NewDispatcher())
	defer exporter.Close()
	if _, err := exporter.StartSync(context.Background(), export.Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"text", "raw"}, {prefix, "0x" + hex.EncodeToString(binary)}}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("CSV did not use the same projected values: rows=%d", len(records))
	}
}
