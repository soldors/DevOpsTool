package mssql

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestLiveCompletionCatalog(t *testing.T) {
	if os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" {
		t.Skip("set OPSTOOL_MSSQL_LIVE=1 and OPSTOOL_MSSQL_HOST/USER/PASSWORD to run authorized live completion checks")
	}
	host := os.Getenv("OPSTOOL_MSSQL_HOST")
	if host == "" {
		host = `np:\\.\pipe\sql\query`
	}
	target := core.Target{AssetID: "live-mssql-completion", Driver: core.DriverMSSQL, Host: host, Port: 1433,
		Database: envOr("OPSTOOL_MSSQL_DB", "master"), ConnectUser: os.Getenv("OPSTOOL_MSSQL_USER"), ReadOnly: true}
	secrets := core.Secrets{"username": os.Getenv("OPSTOOL_MSSQL_USER"), "password": os.Getenv("OPSTOOL_MSSQL_PASSWORD")}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	adapter := New()
	info, err := adapter.Ping(ctx, target, secrets)
	if err != nil {
		t.Fatalf("ping: %v", err)
	}
	mode := "tcp"
	if strings.HasPrefix(strings.ToLower(host), "np:") || strings.Contains(host, `\pipe\`) {
		mode = "named-pipe"
	}
	t.Logf("server=%s database=%s version=%s driver=go-mssqldb mode=%s", info.ServerHost, info.Database, info.Version, mode)

	for _, list := range []browse.CompletionList{browse.CompletionRelations, browse.CompletionFunctions, browse.CompletionProcedures} {
		first, err := adapter.Complete(ctx, target, secrets, browse.CompletionRequest{List: list})
		if err != nil {
			t.Fatalf("%s: %v", list, err)
		}
		second, err := adapter.Complete(ctx, target, secrets, browse.CompletionRequest{List: list})
		if err != nil {
			t.Fatalf("%s repeat: %v", list, err)
		}
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("%s order or identity changed between reads", list)
		}
		for _, item := range first {
			if item.Key == "" {
				t.Fatalf("%s item lost stable identity: %+v", list, item)
			}
		}
		t.Logf("%s=%d", list, len(first))
	}

	schemas, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerSchema,
		Parent: browse.ExplorerEntry{Database: target.Database}}, core.Paging{Limit: 20})
	if err != nil {
		t.Fatalf("schemas: %v", err)
	}
	for _, schema := range schemas {
		parent := browse.ExplorerEntry{Database: target.Database, Schema: schema.Name}
		tables, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: parent}, core.Paging{Limit: 5})
		if err != nil {
			t.Fatalf("tables in %s: %v", schema.Name, err)
		}
		if len(tables) == 0 {
			continue
		}
		table := tables[0]
		relations, err := adapter.Complete(ctx, target, secrets, browse.CompletionRequest{List: browse.CompletionRelations, Schema: schema.Name, Prefix: table.Name})
		if err != nil {
			t.Fatalf("relation completion: %v", err)
		}
		found := false
		for _, item := range relations {
			if item.Name == table.Name && strings.HasPrefix(item.Detail, schema.Name+" ") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("catalog table %s.%s missing from completion: %+v", schema.Name, table.Name, relations)
		}
		columns, err := adapter.Complete(ctx, target, secrets, browse.CompletionRequest{List: browse.CompletionColumns, Schema: schema.Name, Table: table.Name})
		if err != nil || len(columns) == 0 {
			t.Fatalf("column completion for %s.%s: %v (%d)", schema.Name, table.Name, err, len(columns))
		}
		expected, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerColumn, Parent: table}, core.Paging{Limit: 1})
		if err != nil || len(expected) != 1 || columns[0].Name != expected[0].Name {
			t.Fatalf("first column mismatch: completion=%+v explorer=%+v err=%v", columns, expected, err)
		}
		t.Logf("verified schema=%s table=%s columns=%d", schema.Name, table.Name, len(columns))
		return
	}
	t.Log("no visible user table in the authorized database; relation/function/procedure reads still passed")
}
