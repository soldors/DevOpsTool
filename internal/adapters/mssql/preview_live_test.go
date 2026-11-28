package mssql

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestLiveObjectPreview(t *testing.T) {
	if os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" {
		t.Skip("set OPSTOOL_MSSQL_LIVE=1 and OPSTOOL_MSSQL_HOST/USER/PASSWORD to run authorized live object preview checks")
	}
	host := os.Getenv("OPSTOOL_MSSQL_HOST")
	if host == "" {
		host = `np:\\.\pipe\sql\query`
	}
	target := core.Target{AssetID: "live-mssql-preview", Driver: core.DriverMSSQL, Host: host, Port: 1433,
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

	schemas, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerSchema,
		Parent: browse.ExplorerEntry{Database: target.Database}}, core.Paging{Limit: 20})
	if err != nil {
		t.Fatalf("schemas: %v", err)
	}
	for _, schema := range schemas {
		parent := browse.ExplorerEntry{Database: target.Database, Schema: schema.Name}
		tables, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: parent}, core.Paging{Limit: 10})
		if err != nil {
			t.Fatalf("tables in %s: %v", schema.Name, err)
		}
		for _, table := range tables {
			ref := browse.ObjectRef{AssetID: target.AssetID, Driver: target.Driver, Database: table.Database,
				Schema: table.Schema, Relation: table.Name, Kind: browse.ObjectTable, OID: table.OID}
			snapshot, err := adapter.RunObjectPreview(ctx, target, secrets, browse.ObjectPreviewRequest{Object: ref, Limit: 2})
			if err != nil {
				if core.IsKind(err, core.ErrPermission) {
					t.Logf("visible table %s.%s denied SELECT; permission mapping passed", schema.Name, table.Name)
					continue
				}
				t.Fatalf("preview %s.%s: %v", schema.Name, table.Name, err)
			}
			if !strings.HasPrefix(snapshot.SQL, "SELECT TOP (3) ") || !strings.Contains(snapshot.SQL, " FROM ") || snapshot.ReadRows > 2 || len(snapshot.Rows) != snapshot.ReadRows {
				t.Fatalf("bounded preview contract: %+v", snapshot)
			}
			columns, err := adapter.ColumnsForRef(ctx, target, secrets, ref, core.Paging{Limit: 1024})
			if err != nil {
				t.Fatalf("column metadata: %v", err)
			}
			if len(snapshot.Columns) > len(columns.Columns) {
				t.Fatalf("snapshot has columns missing from the catalog page: snapshot=%d catalog=%d", len(snapshot.Columns), len(columns.Columns))
			}
			for i := range snapshot.Columns {
				if snapshot.Columns[i].Name != columns.Columns[i].Name {
					t.Fatalf("column %d changed: %q != %q", i, snapshot.Columns[i].Name, columns.Columns[i].Name)
				}
			}
			t.Logf("verified schema=%s table=%s rows=%d truncated=%v columns=%d", schema.Name, table.Name, len(snapshot.Rows), snapshot.Truncated, len(snapshot.Columns))
			canceled, stop := context.WithCancel(ctx)
			stop()
			if _, err := adapter.RunObjectPreview(canceled, target, secrets, browse.ObjectPreviewRequest{Object: ref, Limit: 1}); !core.IsKind(err, core.ErrCanceled) {
				t.Fatalf("live cancellation mapping: %v", err)
			}
			return
		}
	}
	t.Log("no visible user table with SELECT permission; live preview had no readable object")
}
