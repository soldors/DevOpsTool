package mssql

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
)

func TestLiveLocalDBCompletionIdentityAndPermissions(t *testing.T) {
	fixture := startLocalDBFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	adminTarget := fixture.target
	adminTarget.ConnectUser = fixture.adminLogin
	adminSecrets := core.Secrets{"username": fixture.adminLogin, "password": fixture.adminPassword}
	adminDB := openIsolatedDB(t, ctx, adminTarget, adminSecrets)
	suffix := strings.TrimPrefix(fixture.name, "opstool_")
	database := "opstool_m3_" + suffix
	readerLogin := "opstool_m3_reader_" + suffix
	fallbackLogin := "opstool_m3_fallback_" + suffix
	readerPassword, fallbackPassword := fixturePassword(), fixturePassword()
	createdDatabase, createdReader, createdFallback := false, false, false
	closePools()
	t.Cleanup(func() {
		defer adminDB.Close()
		closePools()
		cleanupCtx, stop := context.WithTimeout(context.Background(), time.Minute)
		defer stop()
		if createdDatabase {
			_, _ = adminDB.ExecContext(cleanupCtx, "ALTER DATABASE "+quoteIdent(database)+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE")
			if _, err := adminDB.ExecContext(cleanupCtx, "DROP DATABASE "+quoteIdent(database)); err != nil {
				t.Errorf("drop isolated database %s: %v", database, err)
				return
			}
			var remaining int
			if err := adminDB.QueryRowContext(cleanupCtx, "SELECT COUNT(*) FROM sys.databases WHERE name = @name", sql.Named("name", database)).Scan(&remaining); err != nil {
				t.Errorf("verify isolated database cleanup: %v", err)
			} else if remaining != 0 {
				t.Errorf("isolated database %s remained after cleanup", database)
			}
		}
		for _, login := range []struct {
			name    string
			created *bool
		}{{fallbackLogin, &createdFallback}, {readerLogin, &createdReader}} {
			if !*login.created {
				continue
			}
			if _, err := adminDB.ExecContext(cleanupCtx, "DROP LOGIN "+quoteIdent(login.name)); err != nil {
				t.Errorf("drop isolated login %s: %v", login.name, err)
				continue
			}
			var remaining int
			if err := adminDB.QueryRowContext(cleanupCtx, "SELECT COUNT(*) FROM sys.server_principals WHERE name = @name", sql.Named("name", login.name)).Scan(&remaining); err != nil {
				t.Errorf("verify isolated login cleanup: %v", err)
			} else if remaining != 0 {
				t.Errorf("isolated login %s remained after cleanup", login.name)
			}
		}
	})
	if _, err := adminDB.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(database)); err != nil {
		t.Fatal(err)
	}
	createdDatabase = true
	for _, login := range []struct {
		name     string
		password string
		created  *bool
	}{{readerLogin, readerPassword, &createdReader}, {fallbackLogin, fallbackPassword, &createdFallback}} {
		query := "CREATE LOGIN " + quoteIdent(login.name) + " WITH PASSWORD = " + fixtureSQLString(login.password) + ", CHECK_POLICY = OFF"
		if _, err := adminDB.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
		*login.created = true
	}
	databaseTarget := adminTarget
	databaseTarget.Database = database
	databaseDB := openIsolatedDB(t, ctx, databaseTarget, adminSecrets)
	defer databaseDB.Close()
	exec := func(query string) {
		t.Helper()
		if _, err := databaseDB.ExecContext(ctx, query); err != nil {
			t.Fatalf("prepare isolated completion fixture: %v", err)
		}
	}
	defaultSchema := "sales]中文"
	table := quoteIdent(defaultSchema) + ".[order]]s]"
	exec("CREATE SCHEMA " + quoteIdent(defaultSchema) + ";")
	exec("CREATE SCHEMA [other];")
	exec("CREATE TABLE " + table + " ([id] int NOT NULL, [allowed] nvarchar(50) NULL, [secret] nvarchar(50) NULL);")
	exec("CREATE TRIGGER [TR_order] ON " + table + " AFTER INSERT AS SELECT 1;")
	exec("CREATE VIEW [other].[order]]s] AS SELECT [id] FROM " + table + ";")
	exec("CREATE TABLE [dbo].[fallback_table] ([id] int);")
	exec("CREATE TABLE [dbo].[hidden_table] ([id] int NOT NULL CONSTRAINT [PK_hidden_table] PRIMARY KEY);")
	exec("CREATE INDEX [IX_hidden_table] ON [dbo].[hidden_table] ([id]);")
	exec("CREATE TRIGGER [TR_hidden_table] ON [dbo].[hidden_table] AFTER INSERT AS SELECT 1;")
	exec("CREATE TABLE [dbo].[update_only] ([id] int, [value] nvarchar(50));")
	exec("CREATE FUNCTION " + quoteIdent(defaultSchema) + ".[计算]]函数]() RETURNS int AS BEGIN RETURN 1; END;")
	exec("CREATE PROCEDURE " + quoteIdent(defaultSchema) + ".[保存]]过程] AS SELECT 1;")
	exec("CREATE FUNCTION " + quoteIdent(defaultSchema) + ".[private_function]() RETURNS int AS BEGIN RETURN 1; END;")
	exec("REVOKE EXECUTE ON OBJECT::" + quoteIdent(defaultSchema) + ".[private_function] FROM PUBLIC;")
	exec("CREATE USER " + quoteIdent(readerLogin) + " FOR LOGIN " + quoteIdent(readerLogin) + " WITH DEFAULT_SCHEMA = " + quoteIdent(defaultSchema) + ";")
	exec("CREATE USER " + quoteIdent(fallbackLogin) + " FOR LOGIN " + quoteIdent(fallbackLogin) + ";")
	exec("GRANT SELECT ([id], [allowed]) ON OBJECT::" + table + " TO " + quoteIdent(readerLogin) + ";")
	exec("GRANT UPDATE ([id]) ON OBJECT::[dbo].[update_only] TO " + quoteIdent(readerLogin) + ";")
	exec("GRANT SELECT ON OBJECT::[other].[order]]s] TO " + quoteIdent(readerLogin) + ";")
	exec("GRANT EXECUTE ON OBJECT::" + quoteIdent(defaultSchema) + ".[计算]]函数] TO " + quoteIdent(readerLogin) + ";")
	exec("GRANT EXECUTE ON OBJECT::" + quoteIdent(defaultSchema) + ".[保存]]过程] TO " + quoteIdent(readerLogin) + ";")
	exec("GRANT SELECT ON OBJECT::[dbo].[fallback_table] TO " + quoteIdent(fallbackLogin) + ";")

	readerSecrets := core.Secrets{"username": readerLogin, "password": readerPassword}
	readerTarget := adminTarget
	readerTarget.AssetID = core.AssetID("asset-" + database)
	readerTarget.Database = database
	readerTarget.ConnectUser = readerLogin
	readerTarget.CredentialRef = "m3-reader"
	readerTarget.ReadOnly = true
	readerDB := openIsolatedDB(t, ctx, readerTarget, readerSecrets)
	defer readerDB.Close()
	var effectiveSchema string
	var visibleColumns, directColumnGrants int
	if err := readerDB.QueryRowContext(ctx, `SELECT SCHEMA_NAME(SCHEMA_ID()),
		(SELECT COUNT(*) FROM `+quoteIdent(database)+`.INFORMATION_SCHEMA.COLUMNS WHERE TABLE_SCHEMA = @schema AND TABLE_NAME = @object),
		(SELECT COUNT(*) FROM `+quoteIdent(database)+`.INFORMATION_SCHEMA.COLUMN_PRIVILEGES WHERE TABLE_SCHEMA = @schema AND TABLE_NAME = @object AND (GRANTEE = USER_NAME() OR GRANTEE = 'public'))`,
		sql.Named("schema", defaultSchema), sql.Named("object", "order]s")).Scan(&effectiveSchema, &visibleColumns, &directColumnGrants); err != nil {
		t.Fatal(err)
	}
	if effectiveSchema != defaultSchema || visibleColumns != 3 || directColumnGrants != 2 {
		t.Fatalf("reader identity schema=%q visibleColumns=%d directColumnGrants=%d", effectiveSchema, visibleColumns, directColumnGrants)
	}
	adapter := New()
	complete := func(target core.Target, secrets core.Secrets, request browse.CompletionRequest) []sqltext.CompletionItem {
		t.Helper()
		items, err := adapter.Complete(ctx, target, secrets, request)
		if err != nil {
			t.Fatalf("complete %+v: %v", request, err)
		}
		return items
	}
	relations := complete(readerTarget, readerSecrets, browse.CompletionRequest{List: browse.CompletionRelations, Prefix: "ORDER"})
	if len(relations) != 1 || relations[0].Name != "order]s" || relations[0].Schema != defaultSchema || relations[0].Key == "" {
		t.Fatalf("default schema/collation completion: %+v", relations)
	}
	treeTables, _, err := adapter.Explore(ctx, readerTarget, readerSecrets, browse.ExplorerRequest{
		Kind: browse.ExplorerTable, Parent: browse.ExplorerEntry{Database: database, Schema: defaultSchema},
	}, core.Paging{Limit: 50})
	if err != nil || len(treeTables) != 1 || treeTables[0].CatalogKey(readerTarget.AssetID) != relations[0].Key {
		t.Fatalf("table tree/completion identity: tree=%+v item=%+v err=%v", treeTables, relations[0], err)
	}
	readTriggers := func(request browse.ExplorerRequest) []browse.ExplorerEntry {
		t.Helper()
		rows, _, err := adapter.Explore(ctx, readerTarget, readerSecrets, request, core.Paging{Limit: 50})
		if err != nil || len(rows) != 1 || rows[0].Name != "TR_order" {
			t.Fatalf("trigger listing: %+v err=%v", rows, err)
		}
		return rows
	}
	tableTrigger := readTriggers(browse.ExplorerRequest{Kind: browse.ExplorerTrigger, Parent: treeTables[0]})[0]
	schemaTrigger := readTriggers(browse.ExplorerRequest{Kind: browse.ExplorerTrigger, Parent: browse.ExplorerEntry{
		Kind: browse.ExplorerSchema, Database: database, Schema: defaultSchema, Name: defaultSchema, OID: 99,
	}})[0]
	searchTrigger := readTriggers(browse.ExplorerRequest{Kind: browse.ExplorerSearch, Parent: browse.ExplorerEntry{Database: database}, Search: "TR_order"})[0]
	if tableTrigger.Parent != "order]s" || tableTrigger.ParentOID != treeTables[0].OID ||
		schemaTrigger.CatalogKey(readerTarget.AssetID) != tableTrigger.CatalogKey(readerTarget.AssetID) ||
		searchTrigger.CatalogKey(readerTarget.AssetID) != tableTrigger.CatalogKey(readerTarget.AssetID) {
		t.Fatalf("trigger parent identity: table=%+v schema=%+v search=%+v", tableTrigger, schemaTrigger, searchTrigger)
	}
	viewItems := complete(readerTarget, readerSecrets, browse.CompletionRequest{List: browse.CompletionRelations, Schema: "other", Prefix: "order"})
	if len(viewItems) != 1 || viewItems[0].Key == relations[0].Key {
		t.Fatalf("same-name view identity: %+v", viewItems)
	}
	searchRows, _, err := adapter.Explore(ctx, readerTarget, readerSecrets, browse.ExplorerRequest{
		Kind: browse.ExplorerSearch, Parent: browse.ExplorerEntry{Database: database}, Search: "order]s",
	}, core.Paging{Limit: 50})
	if err != nil || len(searchRows) != 2 {
		t.Fatalf("literal bracket search: %+v err=%v", searchRows, err)
	}
	keys := map[string]bool{relations[0].Key: true, viewItems[0].Key: true}
	for _, entry := range searchRows {
		if !keys[entry.CatalogKey(readerTarget.AssetID)] {
			t.Fatalf("search key did not reconcile with completion: entry=%+v key=%q expected=%v", entry, entry.CatalogKey(readerTarget.AssetID), keys)
		}
	}
	columns := complete(readerTarget, readerSecrets, browse.CompletionRequest{List: browse.CompletionColumns, Schema: defaultSchema, Table: "order]s"})
	if len(columns) != 2 || columns[0].Name != "id" || columns[1].Name != "allowed" {
		t.Fatalf("column-level permission completion: %+v", columns)
	}
	treeColumns, _, err := adapter.Explore(ctx, readerTarget, readerSecrets, browse.ExplorerRequest{
		Kind: browse.ExplorerColumn, Parent: treeTables[0],
	}, core.Paging{Limit: 50})
	if err != nil || len(treeColumns) != 2 {
		t.Fatalf("column-level permission tree: %+v err=%v", treeColumns, err)
	}
	for i := range columns {
		if columns[i].Key != treeColumns[i].CatalogKey(readerTarget.AssetID) {
			t.Fatalf("column tree/completion identity: tree=%+v item=%+v", treeColumns[i], columns[i])
		}
	}
	if hidden := complete(readerTarget, readerSecrets, browse.CompletionRequest{List: browse.CompletionRelations, Schema: "dbo", Prefix: "hidden"}); len(hidden) != 0 {
		t.Fatalf("hidden relation leaked into completion: %+v", hidden)
	}
	hiddenParent := browse.ExplorerEntry{Database: database, Schema: "dbo", Name: "hidden_table"}
	for _, kind := range []browse.ExplorerKind{browse.ExplorerIndex, browse.ExplorerConstraint, browse.ExplorerTrigger} {
		rows, _, err := adapter.Explore(ctx, readerTarget, readerSecrets, browse.ExplorerRequest{Kind: kind, Parent: hiddenParent}, core.Paging{Limit: 50})
		if err != nil || len(rows) != 0 {
			t.Fatalf("hidden %s leaked into tree: %+v err=%v", kind, rows, err)
		}
	}
	hiddenTables, _, err := adapter.Explore(ctx, readerTarget, readerSecrets, browse.ExplorerRequest{
		Kind: browse.ExplorerTable, Parent: browse.ExplorerEntry{Database: database, Schema: "dbo"}, Search: "hidden",
	}, core.Paging{Limit: 50})
	if err != nil || len(hiddenTables) != 0 {
		t.Fatalf("hidden relation leaked into table tree: %+v err=%v", hiddenTables, err)
	}
	hiddenSearch, _, err := adapter.Explore(ctx, readerTarget, readerSecrets, browse.ExplorerRequest{
		Kind: browse.ExplorerSearch, Parent: browse.ExplorerEntry{Database: database}, Search: "hidden",
	}, core.Paging{Limit: 50})
	if err != nil || len(hiddenSearch) != 0 {
		t.Fatalf("hidden relation leaked into search: %+v err=%v", hiddenSearch, err)
	}
	dboTables, _, err := adapter.Explore(ctx, readerTarget, readerSecrets, browse.ExplorerRequest{
		Kind: browse.ExplorerTable, Parent: browse.ExplorerEntry{Database: database, Schema: "dbo"},
	}, core.Paging{Limit: 50})
	if err != nil || len(dboTables) != 0 {
		t.Fatalf("table tree permissions: %+v err=%v", dboTables, err)
	}
	if updateOnly := complete(readerTarget, readerSecrets, browse.CompletionRequest{List: browse.CompletionRelations, Schema: "dbo", Prefix: "update_only"}); len(updateOnly) != 0 {
		t.Fatalf("UPDATE-only relation leaked into SELECT completion: %+v", updateOnly)
	}
	if updateOnly := complete(readerTarget, readerSecrets, browse.CompletionRequest{List: browse.CompletionColumns, Schema: "dbo", Table: "update_only"}); len(updateOnly) != 0 {
		t.Fatalf("UPDATE-only columns leaked into SELECT completion: %+v", updateOnly)
	}
	updateOnlyColumns, _, err := adapter.Explore(ctx, readerTarget, readerSecrets, browse.ExplorerRequest{
		Kind: browse.ExplorerColumn, Parent: browse.ExplorerEntry{Database: database, Schema: "dbo", Name: "update_only"},
	}, core.Paging{Limit: 50})
	if err != nil || len(updateOnlyColumns) != 0 {
		t.Fatalf("UPDATE-only columns leaked into tree: %+v err=%v", updateOnlyColumns, err)
	}
	if missing := complete(readerTarget, readerSecrets, browse.CompletionRequest{List: browse.CompletionColumns, Schema: defaultSchema, Table: "missing"}); len(missing) != 0 {
		t.Fatalf("missing object produced candidates: %+v", missing)
	}
	functions := complete(readerTarget, readerSecrets, browse.CompletionRequest{List: browse.CompletionFunctions, Schema: defaultSchema, Prefix: "计算"})
	if len(functions) != 1 || functions[0].Key == "" {
		t.Fatalf("function completion: %+v", functions)
	}
	if private := complete(readerTarget, readerSecrets, browse.CompletionRequest{List: browse.CompletionFunctions, Schema: defaultSchema, Prefix: "private"}); len(private) != 0 {
		t.Fatalf("revoked EXECUTE leaked into completion: %+v", private)
	}
	procedures := complete(readerTarget, readerSecrets, browse.CompletionRequest{List: browse.CompletionProcedures, Schema: defaultSchema, Prefix: "保存"})
	if len(procedures) != 1 || procedures[0].Key == "" {
		t.Fatalf("procedure completion: %+v", procedures)
	}
	fallbackSecrets := core.Secrets{"username": fallbackLogin, "password": fallbackPassword}
	fallbackTarget := readerTarget
	fallbackTarget.ConnectUser, fallbackTarget.CredentialRef = fallbackLogin, "m3-fallback"
	fallback := complete(fallbackTarget, fallbackSecrets, browse.CompletionRequest{List: browse.CompletionRelations, Prefix: "fallback"})
	if len(fallback) != 1 || fallback[0].Schema != "dbo" {
		t.Fatalf("dbo fallback completion: %+v", fallback)
	}
	t.Logf("isolated LocalDB %s: default schema, collation, bracket/Unicode keys, column permissions, revoke and missing-object completion passed", fixture.name)
}
