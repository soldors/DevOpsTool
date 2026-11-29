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

	readerSecrets := core.Secrets{"username": readerLogin, "password": readerPassword}
	events := core.NewDispatcher()
	service := browse.NewService(events, liveMSSQLSecretResolver{secrets: readerSecrets})
	t.Cleanup(service.Close)
	service.RegisterReader(core.DriverMSSQL, New())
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
	if _, err := databaseDB.ExecContext(ctx, "DROP TABLE [dbo].[m1_item_6];"); err != nil {
		t.Fatal(err)
	}
	generation++
	refreshed := read(parent, "m1_item_", 3, 6)
	if len(refreshed.Entries) != 0 || refreshed.Page.Total != 6 {
		t.Fatalf("refresh after last-page deletion: %+v", refreshed)
	}
	t.Logf("isolated LocalDB %s: low-privilege search tail totals, cross-database pages, inaccessible database exclusion, duplicate names and refresh deletion passed", fixture.name)
}
