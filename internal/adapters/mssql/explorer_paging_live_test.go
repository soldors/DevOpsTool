package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestLiveLocalDBExplorerPaging(t *testing.T) {
	fixture := startLocalDBFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	adminTarget := fixture.target
	adminTarget.ConnectUser = fixture.adminLogin
	adminSecrets := core.Secrets{"username": fixture.adminLogin, "password": fixture.adminPassword}
	adminDB := openIsolatedDB(t, ctx, adminTarget, adminSecrets)
	suffix := strings.TrimPrefix(fixture.name, "opstool_")
	database := "opstool_m1_" + suffix
	otherDatabase := "opstool_m1_other_" + suffix
	hiddenDatabase := "opstool_m1_hidden_" + suffix
	readerLogin := "opstool_m1_reader_" + suffix
	readerPassword := fixturePassword()
	created := make(map[string]bool)
	createdLogin := false
	closePools()
	t.Cleanup(func() {
		defer adminDB.Close()
		closePools()
		cleanupCtx, stop := context.WithTimeout(context.Background(), time.Minute)
		defer stop()
		for _, name := range []string{hiddenDatabase, otherDatabase, database} {
			if !created[name] {
				continue
			}
			_, _ = adminDB.ExecContext(cleanupCtx, "ALTER DATABASE "+quoteIdent(name)+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE")
			if _, err := adminDB.ExecContext(cleanupCtx, "DROP DATABASE "+quoteIdent(name)); err != nil {
				t.Errorf("drop isolated database %s: %v", name, err)
				continue
			}
			var remaining int
			if err := adminDB.QueryRowContext(cleanupCtx, "SELECT COUNT(*) FROM sys.databases WHERE name = @name", sql.Named("name", name)).Scan(&remaining); err != nil {
				t.Errorf("verify isolated database cleanup: %v", err)
			} else if remaining != 0 {
				t.Errorf("isolated database %s remained after cleanup", name)
			}
		}
		if createdLogin {
			if _, err := adminDB.ExecContext(cleanupCtx, "DROP LOGIN "+quoteIdent(readerLogin)); err != nil {
				t.Errorf("drop isolated login %s: %v", readerLogin, err)
				return
			}
			var remaining int
			if err := adminDB.QueryRowContext(cleanupCtx, "SELECT COUNT(*) FROM sys.server_principals WHERE name = @name", sql.Named("name", readerLogin)).Scan(&remaining); err != nil {
				t.Errorf("verify isolated login cleanup: %v", err)
			} else if remaining != 0 {
				t.Errorf("isolated login %s remained after cleanup", readerLogin)
			}
		}
	})
	for _, name := range []string{database, otherDatabase, hiddenDatabase} {
		if _, err := adminDB.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(name)); err != nil {
			t.Fatal(err)
		}
		created[name] = true
	}
	loginQuery := "CREATE LOGIN " + quoteIdent(readerLogin) + " WITH PASSWORD = " + fixtureSQLString(readerPassword) + ", CHECK_POLICY = OFF"
	if _, err := adminDB.ExecContext(ctx, loginQuery); err != nil {
		t.Fatal(err)
	}
	createdLogin = true
	databaseTarget := adminTarget
	databaseTarget.Database = database
	databaseDB := openIsolatedDB(t, ctx, databaseTarget, adminSecrets)
	defer databaseDB.Close()
	otherTarget := adminTarget
	otherTarget.Database = otherDatabase
	otherDB := openIsolatedDB(t, ctx, otherTarget, adminSecrets)
	defer otherDB.Close()
	hiddenTarget := adminTarget
	hiddenTarget.Database = hiddenDatabase
	hiddenDB := openIsolatedDB(t, ctx, hiddenTarget, adminSecrets)
	defer hiddenDB.Close()
	exec := func(db *sql.DB, query string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatalf("prepare isolated explorer fixture: %v", err)
		}
	}
	exec(databaseDB, "CREATE SCHEMA [a];")
	exec(databaseDB, "CREATE SCHEMA [b];")
	for i := 0; i < 7; i++ {
		exec(databaseDB, fmt.Sprintf("CREATE TABLE [dbo].[m1_item_%d] ([id] int NOT NULL);", i))
	}
	exec(databaseDB, "CREATE TABLE [a].[m1_dup] ([id] int);")
	exec(databaseDB, "CREATE VIEW [b].[m1_dup] AS SELECT [id] FROM [a].[m1_dup];")
	exec(databaseDB, "CREATE TABLE [dbo].[m1_cross_a] ([id] int);")
	exec(otherDB, "CREATE TABLE [dbo].[m1_cross_b] ([id] int);")
	exec(otherDB, "CREATE TABLE [dbo].[m1_cross_c] ([id] int);")
	exec(otherDB, "CREATE TABLE [dbo].[meta_private_table] ([id] int);")
	exec(otherDB, "CREATE TABLE [dbo].[meta_denied] ([allowed] int NULL, [denied] int NULL);")
	exec(otherDB, "CREATE FUNCTION [dbo].[meta_tvf]() RETURNS TABLE AS RETURN (SELECT 1 AS id);")
	exec(otherDB, "CREATE FUNCTION [dbo].[meta_scalar]() RETURNS int AS BEGIN RETURN 1; END;")
	exec(otherDB, "CREATE FUNCTION [dbo].[meta_hidden_tvf]() RETURNS TABLE AS RETURN (SELECT 1 AS id);")
	exec(otherDB, "REVOKE SELECT ON OBJECT::[dbo].[meta_hidden_tvf] FROM PUBLIC;")
	exec(otherDB, "CREATE PROCEDURE [dbo].[meta_proc] AS BEGIN SELECT 1; END;")
	exec(hiddenDB, "CREATE TABLE [dbo].[m1_cross_hidden] ([id] int);")
	exec(hiddenDB, "REVOKE CONNECT FROM guest;")
	for _, db := range []*sql.DB{databaseDB, otherDB} {
		exec(db, "CREATE USER "+quoteIdent(readerLogin)+" FOR LOGIN "+quoteIdent(readerLogin)+";")
	}
	exec(databaseDB, "GRANT SELECT ON SCHEMA::[dbo] TO "+quoteIdent(readerLogin)+";")
	exec(databaseDB, "GRANT SELECT ON SCHEMA::[a] TO "+quoteIdent(readerLogin)+";")
	exec(databaseDB, "GRANT SELECT ON SCHEMA::[b] TO "+quoteIdent(readerLogin)+";")
	exec(otherDB, "GRANT SELECT ON OBJECT::[dbo].[m1_cross_b] TO "+quoteIdent(readerLogin)+";")
	exec(otherDB, "GRANT SELECT ([id]) ON OBJECT::[dbo].[m1_cross_c] TO "+quoteIdent(readerLogin)+";")
	exec(otherDB, "GRANT SELECT ON OBJECT::[dbo].[meta_tvf] TO "+quoteIdent(readerLogin)+";")
	exec(otherDB, "GRANT EXECUTE ON OBJECT::[dbo].[meta_scalar] TO "+quoteIdent(readerLogin)+";")
	exec(otherDB, "GRANT EXECUTE ON OBJECT::[dbo].[meta_proc] TO "+quoteIdent(readerLogin)+";")
	exec(otherDB, "GRANT SELECT ON OBJECT::[dbo].[meta_denied] TO "+quoteIdent(readerLogin)+";")
	exec(otherDB, "DENY SELECT ([denied]) ON OBJECT::[dbo].[meta_denied] TO "+quoteIdent(readerLogin)+";")

	readerSecrets := core.Secrets{"username": readerLogin, "password": readerPassword}
	adapter := New()
	events := core.NewDispatcher()
	service := browse.NewService(events, liveMSSQLSecretResolver{secrets: readerSecrets})
	t.Cleanup(service.Close)
	service.RegisterReader(core.DriverMSSQL, adapter)
	stream := make(chan core.Event, 32)
	events.Subscribe(func(event core.Event) {
		if event.Kind == core.EventBrowse && core.BrowseState(event.State).Terminal() {
			stream <- event
		}
	})
	target := adminTarget
	target.AssetID = core.AssetID("asset-" + database)
	target.Database = database
	target.ConnectUser = readerLogin
	target.CredentialRef = "m1-localdb"
	target.ReadOnly = true
	generation := uint64(1)
	read := func(parent browse.ExplorerEntry, search string, limit, offset int) *browse.BrowseResult {
		t.Helper()
		request := browse.BrowseRequest{
			Kind:     browse.KindExplorer,
			Explorer: &browse.ExplorerRequest{Kind: browse.ExplorerSearch, Parent: parent, Search: search},
			Page:     core.Paging{Limit: limit, Offset: offset},
		}
		id, err := service.Start(ctx, target, "m1-session", generation, request)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case event := <-stream:
			if event.ID != string(id) || event.State != string(core.BrowseReady) || event.Err != nil || event.Generation != generation {
				t.Fatalf("search terminal: %+v", event)
			}
			return event.Payload.(*browse.BrowseResult)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return nil
		}
	}
	parent := browse.ExplorerEntry{Database: database, Schema: "dbo"}
	for _, offset := range []int{0, 3, 6, 7, 9} {
		result := read(parent, "m1_item_", 3, offset)
		wantRows := 3
		if offset >= 6 {
			wantRows = max(0, 7-offset)
		}
		if len(result.Entries) != wantRows || result.Page.Total != 7 {
			t.Fatalf("offset %d: rows=%d page=%+v", offset, len(result.Entries), result.Page)
		}
	}
	duplicates := read(browse.ExplorerEntry{Database: database}, "m1_dup", 10, 0)
	if len(duplicates.Entries) != 2 || duplicates.Entries[0].Key(target.AssetID) == duplicates.Entries[1].Key(target.AssetID) {
		t.Fatalf("same-name identities collapsed: %+v", duplicates.Entries)
	}
	for _, offset := range []int{0, 1, 2, 3, 5} {
		result := read(browse.ExplorerEntry{}, "m1_cross_", 2, offset)
		wantRows := 2
		if offset >= 2 {
			wantRows = max(0, 3-offset)
		}
		if len(result.Entries) != wantRows || result.Page.Total != 3 {
			t.Fatalf("cross-database offset %d: rows=%d page=%+v", offset, len(result.Entries), result.Page)
		}
		for i, entry := range result.Entries {
			if entry.Database == "" || (i > 0 && entry.Database < result.Entries[i-1].Database) {
				t.Fatalf("cross-database order is not deterministic: %+v", result.Entries)
			}
		}
	}
	readerOther := target
	readerOther.Database = otherDatabase
	verify := openIsolatedDB(t, ctx, readerOther, readerSecrets)
	defer verify.Close()
	var tvfID int
	if err := verify.QueryRowContext(ctx, "SELECT id FROM dbo.meta_tvf()").Scan(&tvfID); err != nil || tvfID != 1 {
		t.Fatalf("fixture reader should be authorized to use TVF: id=%d err=%v", tvfID, err)
	}
	if rows, err := verify.QueryContext(ctx, "SELECT denied FROM dbo.meta_denied"); err == nil {
		rows.Close()
		t.Fatal("fixture reader should be denied from reading denied column")
	}
	if rows, err := verify.QueryContext(ctx, "SELECT allowed FROM dbo.meta_denied"); err != nil {
		t.Fatalf("fixture reader should read allowed column: %v", err)
	} else {
		rows.Close()
	}
	masterTarget := target
	masterTarget.Database = "master"
	exploreDirect := func(readTarget core.Target, req browse.ExplorerRequest) ([]browse.ExplorerEntry, core.Paging) {
		t.Helper()
		entries, page, err := adapter.Explore(ctx, readTarget, readerSecrets, req, core.Paging{Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		return entries, page
	}
	entryByName := func(entries []browse.ExplorerEntry, name string) (browse.ExplorerEntry, bool) {
		for _, entry := range entries {
			if entry.Name == name {
				return entry, true
			}
		}
		return browse.ExplorerEntry{}, false
	}
	tableParent := browse.ExplorerEntry{Database: otherDatabase, Schema: "dbo"}
	treeTables, tablePage := exploreDirect(masterTarget, browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: tableParent})
	if tablePage.Total != 3 {
		t.Fatalf("cross-database table total=%d, want 3", tablePage.Total)
	}
	crossTree, ok := entryByName(treeTables, "m1_cross_c")
	if !ok {
		t.Fatalf("column-granted table missing from master tree: %+v", treeTables)
	}
	if _, ok := entryByName(treeTables, "meta_private_table"); ok {
		t.Fatalf("ungranted table leaked into master tree: %+v", treeTables)
	}
	directTables, _ := exploreDirect(readerOther, browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: tableParent})
	crossDirect, ok := entryByName(directTables, "m1_cross_c")
	if !ok || crossDirect.CatalogKey(target.AssetID) != crossTree.CatalogKey(target.AssetID) {
		t.Fatalf("direct/master table identity mismatch: direct=%+v master=%+v", crossDirect, crossTree)
	}
	scopedSearch, _ := exploreDirect(masterTarget, browse.ExplorerRequest{
		Kind: browse.ExplorerSearch, Parent: browse.ExplorerEntry{Database: otherDatabase}, Search: "m1_cross_c",
	})
	if len(scopedSearch) != 1 || scopedSearch[0].CatalogKey(target.AssetID) != crossTree.CatalogKey(target.AssetID) {
		t.Fatalf("scoped search identity mismatch: %+v", scopedSearch)
	}
	masterColumns, _ := exploreDirect(masterTarget, browse.ExplorerRequest{Kind: browse.ExplorerColumn, Parent: crossTree})
	directColumns, _ := exploreDirect(readerOther, browse.ExplorerRequest{Kind: browse.ExplorerColumn, Parent: crossDirect})
	if len(masterColumns) != 1 || masterColumns[0].Name != "id" || len(directColumns) != 1 ||
		masterColumns[0].CatalogKey(target.AssetID) != directColumns[0].CatalogKey(target.AssetID) {
		t.Fatalf("cross-database column grants differ: master=%+v direct=%+v", masterColumns, directColumns)
	}
	functionParent := browse.ExplorerEntry{Database: otherDatabase, Schema: "dbo"}
	functions, functionPage := exploreDirect(masterTarget, browse.ExplorerRequest{Kind: browse.ExplorerFunction, Parent: functionParent})
	if functionPage.Total != 2 {
		t.Fatalf("function total=%d, want 2", functionPage.Total)
	}
	tvfTree, tvfOK := entryByName(functions, "meta_tvf")
	scalarTree, scalarOK := entryByName(functions, "meta_scalar")
	if !tvfOK || !scalarOK {
		t.Fatalf("authorized functions missing from master tree: %+v", functions)
	}
	if _, ok := entryByName(functions, "meta_hidden_tvf"); ok {
		t.Fatalf("ungranted TVF leaked into function tree: %+v", functions)
	}
	tvfSearch, _ := exploreDirect(masterTarget, browse.ExplorerRequest{
		Kind: browse.ExplorerSearch, Parent: browse.ExplorerEntry{Database: otherDatabase}, Search: "meta_tvf",
	})
	if len(tvfSearch) != 1 || tvfSearch[0].CatalogKey(target.AssetID) != tvfTree.CatalogKey(target.AssetID) {
		t.Fatalf("TVF search identity mismatch: tree=%+v search=%+v", tvfTree, tvfSearch)
	}
	functionItems, err := adapter.Complete(ctx, readerOther, readerSecrets, browse.CompletionRequest{
		List: browse.CompletionFunctions, Schema: "dbo", Prefix: "meta_",
	})
	if err != nil || len(functionItems) != 2 {
		t.Fatalf("function completion items=%+v err=%v", functionItems, err)
	}
	functionKeys := map[string]bool{tvfTree.CatalogKey(target.AssetID): true, scalarTree.CatalogKey(target.AssetID): true}
	for _, item := range functionItems {
		if !functionKeys[item.Key] {
			t.Fatalf("function completion identity mismatch: item=%+v tree=%+v", item, functions)
		}
	}
	procedures, procedurePage := exploreDirect(masterTarget, browse.ExplorerRequest{Kind: browse.ExplorerProcedure, Parent: functionParent})
	if procedurePage.Total != 1 || len(procedures) != 1 || procedures[0].Name != "meta_proc" {
		t.Fatalf("procedure tree permissions: %+v total=%d", procedures, procedurePage.Total)
	}
	procedureItems, err := adapter.Complete(ctx, readerOther, readerSecrets, browse.CompletionRequest{
		List: browse.CompletionProcedures, Schema: "dbo", Prefix: "meta_proc",
	})
	if err != nil || len(procedureItems) != 1 || procedureItems[0].Key != procedures[0].CatalogKey(target.AssetID) {
		t.Fatalf("procedure completion identity: items=%+v tree=%+v err=%v", procedureItems, procedures, err)
	}
	deniedTree, ok := entryByName(treeTables, "meta_denied")
	if !ok {
		t.Fatalf("table with an allowed column missing from master tree: %+v", treeTables)
	}
	deniedColumns, _ := exploreDirect(masterTarget, browse.ExplorerRequest{Kind: browse.ExplorerColumn, Parent: deniedTree})
	deniedItems, err := adapter.Complete(ctx, readerOther, readerSecrets, browse.CompletionRequest{
		List: browse.CompletionColumns, Schema: "dbo", Table: "meta_denied",
	})
	if err != nil || len(deniedColumns) != 1 || deniedColumns[0].Name != "allowed" || len(deniedItems) != 1 || deniedItems[0].Name != "allowed" {
		t.Fatalf("column denial mismatch: tree=%+v completion=%+v err=%v", deniedColumns, deniedItems, err)
	}
	if _, err := databaseDB.ExecContext(ctx, "DROP TABLE [dbo].[m1_item_6];"); err != nil {
		t.Fatal(err)
	}
	generation++
	refreshed := read(parent, "m1_item_", 3, 6)
	if len(refreshed.Entries) != 0 || refreshed.Page.Total != 6 {
		t.Fatalf("refresh after last-page deletion: %+v", refreshed)
	}
	t.Logf("isolated LocalDB %s: low-privilege search tail totals, cross-database pages, requested-database rights, TVF/scalar/procedure permissions, column denial, inaccessible database exclusion, duplicate names and refresh deletion passed", fixture.name)
}
