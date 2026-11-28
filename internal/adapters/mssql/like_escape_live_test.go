package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
)

func liveMSSQLIdentity(t *testing.T) (core.Target, core.Secrets) {
	t.Helper()
	login := os.Getenv("OPSTOOL_MSSQL_USER")
	secrets := core.Secrets{"password": os.Getenv("OPSTOOL_MSSQL_PASSWORD")}
	if login == "" && runtime.GOOS == "windows" && secrets["password"] == "" {
		secrets = nil
	} else {
		if login == "" {
			t.Skip("set OPSTOOL_MSSQL_USER/PASSWORD or run on Windows with an authorized integrated identity")
		}
		secrets["username"] = login
	}
	target := core.Target{AssetID: "live-mssql-like", Driver: core.DriverMSSQL, Host: envOr("OPSTOOL_MSSQL_HOST", `np:\\.\pipe\sql\query`),
		Port: 1433, Database: envOr("OPSTOOL_MSSQL_DB", "master"), ConnectUser: login, ReadOnly: true}
	return target, secrets
}

func TestLiveMSSQLLikeLiteralMatching(t *testing.T) {
	if os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" || os.Getenv("OPSTOOL_MSSQL_ALLOW_FIXTURE") != "1" {
		t.Skip("set OPSTOOL_MSSQL_LIVE=1 and OPSTOOL_MSSQL_ALLOW_FIXTURE=1 to create an isolated read-only matching fixture database")
	}
	target, secrets := liveMSSQLIdentity(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	masterDSN, err := ConnString(target, secrets)
	if err != nil {
		t.Fatal(err)
	}
	masterDB, err := sql.Open(driverName, masterDSN)
	if err != nil {
		t.Fatal(err)
	}
	masterDB.SetMaxOpenConns(1)
	fixture := fmt.Sprintf("opstool_like_%d", time.Now().UnixNano())
	if _, err := masterDB.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(fixture)); err != nil {
		masterDB.Close()
		t.Fatalf("create isolated fixture database: %v", err)
	}
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		_, _ = masterDB.ExecContext(cleanupCtx, "ALTER DATABASE "+quoteIdent(fixture)+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE")
		_, _ = masterDB.ExecContext(cleanupCtx, "DROP DATABASE "+quoteIdent(fixture))
		_ = masterDB.Close()
	}()
	target.Database = fixture
	fixtureDSN, err := ConnString(target, secrets)
	if err != nil {
		t.Fatal(err)
	}
	fixtureDB, err := sql.Open(driverName, fixtureDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer fixtureDB.Close()
	schema := "s p]ace"
	if _, err := fixtureDB.ExecContext(ctx, "CREATE SCHEMA "+quoteIdent(schema)); err != nil {
		t.Fatal(err)
	}
	tableNames := []string{"plain", "percent%name", "under_name", "left[bracket", "bracket]close", `back\slash`, "中文 表"}
	for _, name := range tableNames {
		qualified := quoteIdent(fixture) + "." + quoteIdent(schema) + "." + quoteIdent(name)
		if _, err := fixtureDB.ExecContext(ctx, "CREATE TABLE "+qualified+" ([id] int)"); err != nil {
			t.Fatalf("create table %q: %v", name, err)
		}
	}
	columnTable := "column_fixture"
	columnNames := []string{"plain", "col%percent", "col_under", "col[left", "col]right", `col\slash`, "中文 列"}
	columnSQL := quoteIdent(fixture) + "." + quoteIdent(schema) + "." + quoteIdent(columnTable) + " ("
	for i, name := range columnNames {
		if i > 0 {
			columnSQL += ", "
		}
		columnSQL += quoteIdent(name) + " int"
	}
	columnSQL += ")"
	if _, err := fixtureDB.ExecContext(ctx, "CREATE TABLE "+columnSQL); err != nil {
		t.Fatal(err)
	}

	adapter := New()
	expectedTables := map[string]string{"": "plain", "中文": "中文 表", "%": "percent%name", "_": "under_name", "[": "left[bracket", "]": "bracket]close", `\`: `back\slash`}
	for token, expected := range expectedTables {
		items, err := adapter.Complete(ctx, target, secrets, browse.CompletionRequest{List: browse.CompletionRelations, Schema: schema, Prefix: token})
		if err != nil {
			t.Fatalf("table completion prefix=%q: %v", token, err)
		}
		names := completionNames(items)
		assertLiteralMatches(t, "table completion", token, expected, names)
		if token == "" && len(names) != len(tableNames)+1 {
			t.Fatalf("empty prefix returned %d tables, want %d: %q", len(names), len(tableNames)+1, names)
		}
		t.Logf("table completion prefix=%q matches=%q", token, names)
	}
	expectedColumns := map[string]string{"": "plain", "中文": "中文 列", "%": "col%percent", "_": "col_under", "[": "col[left", "]": "col]right", `\`: `col\slash`}
	for token, expected := range expectedColumns {
		items, err := adapter.Complete(ctx, target, secrets, browse.CompletionRequest{List: browse.CompletionColumns, Schema: schema, Table: columnTable, Prefix: token})
		if err != nil {
			t.Fatalf("column completion prefix=%q: %v", token, err)
		}
		names := completionNames(items)
		assertLiteralMatches(t, "column completion", token, expected, names)
		if token == "" && len(names) != len(columnNames) {
			t.Fatalf("empty prefix returned %d columns, want %d: %q", len(names), len(columnNames), names)
		}
		t.Logf("column completion prefix=%q matches=%q", token, names)
	}
	for token, expected := range expectedTables {
		entries, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerSearch,
			Parent: browse.ExplorerEntry{Database: fixture, Schema: schema}, Search: token}, core.Paging{Limit: 100})
		if err != nil {
			t.Fatalf("object search=%q: %v", token, err)
		}
		names := make([]string, len(entries))
		for i := range entries {
			names[i] = entries[i].Name
		}
		if token == "" {
			if len(names) != 0 {
				t.Fatalf("empty object search should remain empty: %q", names)
			}
			t.Log("object search empty input matches=[]")
			continue
		}
		assertLiteralMatches(t, "object search", token, expected, names)
		t.Logf("object search=%q matches=%q", token, names)
	}
	for _, list := range []browse.CompletionList{browse.CompletionRelations, browse.CompletionColumns} {
		req := browse.CompletionRequest{List: list, Schema: schema, Prefix: "missing-literal"}
		if list == browse.CompletionColumns {
			req.Table = columnTable
		}
		items, err := adapter.Complete(ctx, target, secrets, req)
		if err != nil || len(items) != 0 {
			t.Fatalf("nonmatching %s prefix: items=%+v err=%v", list, items, err)
		}
		t.Logf("%s nonmatching prefix=%q matches=[]", list, req.Prefix)
	}
}

func completionNames(items []sqltext.CompletionItem) []string {
	names := make([]string, len(items))
	for i := range items {
		names[i] = items[i].Name
	}
	return names
}

func assertLiteralMatches(t *testing.T, operation, token, expected string, names []string) {
	t.Helper()
	if token == "" {
		found := false
		for _, name := range names {
			found = found || name == expected
		}
		if !found {
			t.Fatalf("%s empty input missing %q: %q", operation, expected, names)
		}
		return
	}
	found := false
	for _, name := range names {
		if !strings.Contains(strings.ToLower(name), strings.ToLower(token)) {
			t.Fatalf("%s token=%q returned nonmatching %q in %q", operation, token, name, names)
		}
		found = found || strings.EqualFold(name, expected)
	}
	if !found {
		t.Fatalf("%s token=%q missing literal %q in %q", operation, token, expected, names)
	}
}
