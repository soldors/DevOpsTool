package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestObjectMenuArgumentAndExportValues(t *testing.T) {
	values, ok := functionArguments("41, 'a,b''c', NULL")
	if !ok || !reflect.DeepEqual(values, []string{"41", "'a,b''c'", "NULL"}) {
		t.Fatalf("parsed function arguments: %v %v", values, ok)
	}
	for _, invalid := range []string{"1; DROP TABLE x", "'single", "1+2", "1,,NULL"} {
		if _, ok := functionArguments(invalid); ok {
			t.Fatalf("untrusted argument accepted: %s", invalid)
		}
	}
	path := filepath.Join(t.TempDir(), "out.json")
	header := []string{"name", "name"}
	count, err := writeRelationExport(context.Background(), path, browse.ExplorerEntry{Kind: browse.ExplorerView},
		tableExportOptions{Format: "json"}, "mssql", func() ([]string, error) { return header, nil },
		func(send func([]string, core.Row) error) (int, error) {
			return 1, send(header, core.Row{{Value: "文本", Text: "文本"}, {}})
		})
	if err != nil || count != 1 {
		t.Fatalf("JSON export: %d %v", count, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Columns []string
		Rows    [][]any
	}
	if err := json.Unmarshal(raw, &result); err != nil || !reflect.DeepEqual(result.Columns, header) ||
		!reflect.DeepEqual(result.Rows, [][]any{{"文本", nil}}) {
		t.Fatalf("JSON export lost column ordering or null: %s %v", raw, err)
	}

	trg := browse.ExplorerEntry{Kind: browse.ExplorerTrigger, Schema: "a", Name: "trg", ParentSchema: "b", Parent: "items", TriggerStatus: "已禁用"}
	ddl, err := objectExportSQL(trg, "mssql", "ALTER TRIGGER [a].[trg] ON [b].[items] AFTER INSERT AS SELECT 1;")
	if err != nil || !strings.HasPrefix(ddl, "CREATE TRIGGER [a].[trg]") || !strings.Contains(ddl, "\nGO\nDISABLE TRIGGER [a].[trg] ON [b].[items]") {
		t.Fatalf("trigger export did not preserve definition and state: %s %v", ddl, err)
	}
}
