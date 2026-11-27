package mssql

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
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
