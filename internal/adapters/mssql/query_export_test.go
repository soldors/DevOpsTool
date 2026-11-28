package mssql

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/export"
	"opstool/internal/core/result"
)

func TestTextQueryFilterViewAndCSVUseSameSnapshot(t *testing.T) {
	connector := &previewConnector{
		columns: []string{"id", "amount", "label", "nullable", "empty", "raw"},
		types:   []string{"bigint", "decimal", "nvarchar", "nvarchar", "nvarchar", "varbinary"},
		values: [][]driver.Value{
			{int64(2), []byte("10.50"), `keep, "quoted"`, nil, "", []byte{0x01}},
			{int64(1), []byte("2.00"), "drop", "value", "", []byte{0x02}},
			{int64(10), []byte("-1.00"), "=keep\nline", "NULL", "", []byte{0x03}},
		},
	}
	installQueryConnector(t, connector)
	snapshot, err := New().RunQuery(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"},
		"SELECT [id], [amount], [label], [nullable], [empty], [raw]", 10)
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
		t.Fatalf("filtered text-query view lost snapshot identity: %+v", rows)
	}
	path := filepath.Join(t.TempDir(), "query.csv")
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
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"id", "amount", "label", "nullable", "empty", "raw"},
		{"10", "-1.00", "'=keep\nline", "NULL", "", "0x03"},
		{"2", "10.50", `keep, "quoted"`, "", "", "0x01"},
	}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("independent text-query CSV readback:\n got %#v\nwant %#v", records, want)
	}
	if snapshot.ReadRows != 3 || snapshot.Rows[0][1].Text != "10.50" || snapshot.Rows[2][2].Text != "=keep\nline" || !strings.Contains(string(data[3:]), "\r\n") {
		t.Fatalf("export mutated or diverged from frozen text-query snapshot: %+v", snapshot)
	}
}
