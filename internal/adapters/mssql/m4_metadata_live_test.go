//go:build live

package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
)

type m4MetadataMetrics struct {
	core.CatalogReader
	mu              sync.Mutex
	calls           int
	browseCalls     int
	completionCalls int
	active          int
	peak            int
	entered         chan struct{}
}

func (m *m4MetadataMetrics) begin() func() {
	m.mu.Lock()
	m.calls++
	m.active++
	if m.active > m.peak {
		m.peak = m.active
	}
	m.mu.Unlock()
	select {
	case m.entered <- struct{}{}:
	default:
	}
	return func() {
		m.mu.Lock()
		m.active--
		m.mu.Unlock()
	}
}

func (m *m4MetadataMetrics) Explore(ctx context.Context, target core.Target, secrets core.Secrets, request browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	done := m.begin()
	defer done()
	m.mu.Lock()
	m.browseCalls++
	m.mu.Unlock()
	return m.CatalogReader.(browse.ExplorerCatalogReader).Explore(ctx, target, secrets, request, page)
}

func (m *m4MetadataMetrics) Complete(ctx context.Context, target core.Target, secrets core.Secrets, request browse.CompletionRequest) ([]sqltext.CompletionItem, error) {
	done := m.begin()
	defer done()
	m.mu.Lock()
	m.completionCalls++
	m.mu.Unlock()
	return m.CatalogReader.(browse.CompletionCatalogReader).Complete(ctx, target, secrets, request)
}

func (m *m4MetadataMetrics) snapshot() (calls, browseCalls, completionCalls, active, peak int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls, m.browseCalls, m.completionCalls, m.active, m.peak
}

type m4MetadataResolver struct{ secrets core.Secrets }

func (r m4MetadataResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return r.secrets, nil
}

type m4MetadataEvents struct {
	mu     sync.Mutex
	events []core.Event
}

func (e *m4MetadataEvents) subscribe(dispatcher *core.Dispatcher) {
	dispatcher.Subscribe(func(event core.Event) {
		if event.Kind != core.EventBrowse {
			return
		}
		e.mu.Lock()
		e.events = append(e.events, event)
		e.mu.Unlock()
	})
}

func (e *m4MetadataEvents) wait(id core.BrowseID) (core.Event, bool) {
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		e.mu.Lock()
		for _, event := range e.events {
			if event.ID == string(id) && core.BrowseState(event.State).Terminal() {
				e.mu.Unlock()
				return event, true
			}
		}
		e.mu.Unlock()
		time.Sleep(time.Millisecond)
	}
	return core.Event{}, false
}

func (e *m4MetadataEvents) waitT(t *testing.T, id core.BrowseID) core.Event {
	t.Helper()
	event, ok := e.wait(id)
	if !ok {
		t.Fatalf("browse %s did not terminate", id)
	}
	return event
}

func TestM4MetadataLiveMSSQL(t *testing.T) {
	fixture := startLocalDBFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	adminTarget := fixture.target
	adminTarget.ConnectUser = fixture.adminLogin
	adminSecrets := core.Secrets{"username": fixture.adminLogin, "password": fixture.adminPassword}
	adminDB := openIsolatedDB(t, ctx, adminTarget, adminSecrets)
	suffix := strings.TrimPrefix(fixture.name, "opstool_")
	database := "opstool_m4_" + suffix
	otherDatabase := "opstool_m4_other_" + suffix
	hiddenDatabase := "opstool_m4_hidden_" + suffix
	readerLogin := "opstool_m4_reader_" + suffix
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
				t.Errorf("isolated login %s remained after cleanup: %d", readerLogin, remaining)
			}
		}
	})
	for _, name := range []string{database, otherDatabase, hiddenDatabase} {
		if _, err := adminDB.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(name)); err != nil {
			t.Fatal(err)
		}
		created[name] = true
	}
	if _, err := adminDB.ExecContext(ctx, "CREATE LOGIN "+quoteIdent(readerLogin)+" WITH PASSWORD = "+fixtureSQLString(readerPassword)+", CHECK_POLICY = OFF"); err != nil {
		t.Fatal(err)
	}
	createdLogin = true
	openDatabase := func(name string) *sql.DB {
		t.Helper()
		target := adminTarget
		target.Database = name
		return openIsolatedDB(t, ctx, target, adminSecrets)
	}
	databaseDB := openDatabase(database)
	defer databaseDB.Close()
	otherDB := openDatabase(otherDatabase)
	defer otherDB.Close()
	hiddenDB := openDatabase(hiddenDatabase)
	defer hiddenDB.Close()
	exec := func(db *sql.DB, query string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatalf("prepare isolated M4 fixture: %v", err)
		}
	}
	for i := 0; i < 120; i++ {
		exec(databaseDB, fmt.Sprintf("CREATE TABLE [dbo].[wide_%03d] ([id] int NOT NULL, [label] nvarchar(40) NULL);", i))
	}
	for i := 0; i < 20; i++ {
		exec(databaseDB, fmt.Sprintf("CREATE VIEW [dbo].[wide_view_%03d] AS SELECT [id] FROM [dbo].[wide_%03d];", i, i))
		exec(databaseDB, fmt.Sprintf("CREATE FUNCTION [dbo].[wide_fn_%03d](@n int) RETURNS int AS BEGIN RETURN @n; END;", i))
	}
	for i := 0; i < 10; i++ {
		exec(databaseDB, fmt.Sprintf("CREATE PROCEDURE [dbo].[wide_proc_%03d] AS BEGIN SELECT 1; END;", i))
		exec(databaseDB, fmt.Sprintf("CREATE SEQUENCE [dbo].[wide_seq_%03d] START WITH 1;", i))
	}
	for i := 0; i < 20; i++ {
		exec(databaseDB, fmt.Sprintf("GRANT EXECUTE ON OBJECT::[dbo].[wide_fn_%03d] TO PUBLIC;", i))
	}
	for i := 0; i < 10; i++ {
		exec(databaseDB, fmt.Sprintf("GRANT EXECUTE ON OBJECT::[dbo].[wide_proc_%03d] TO PUBLIC;", i))
		exec(databaseDB, fmt.Sprintf("GRANT VIEW DEFINITION ON OBJECT::[dbo].[wide_seq_%03d] TO PUBLIC;", i))
	}
	exec(databaseDB, "CREATE SCHEMA [revoke_schema];")
	exec(databaseDB, "CREATE TABLE [revoke_schema].[revoke_probe] ([id] int);")
	exec(databaseDB, "REVOKE EXECUTE ON OBJECT::[dbo].[wide_fn_000] FROM PUBLIC;")
	for i := 0; i < 30; i++ {
		exec(otherDB, fmt.Sprintf("CREATE TABLE [dbo].[wide_other_%03d] ([id] int);", i))
	}
	exec(hiddenDB, "CREATE TABLE [dbo].[wide_hidden] ([id] int); REVOKE CONNECT FROM guest;")
	for _, db := range []*sql.DB{databaseDB, otherDB} {
		exec(db, "CREATE USER "+quoteIdent(readerLogin)+" FOR LOGIN "+quoteIdent(readerLogin)+";")
	}
	exec(databaseDB, "GRANT SELECT ON SCHEMA::[dbo] TO "+quoteIdent(readerLogin)+";")
	exec(databaseDB, "GRANT SELECT ON OBJECT::[revoke_schema].[revoke_probe] TO "+quoteIdent(readerLogin)+";")
	exec(databaseDB, "GRANT EXECUTE ON OBJECT::[dbo].[wide_fn_000] TO "+quoteIdent(readerLogin)+";")
	exec(otherDB, "GRANT SELECT ON SCHEMA::[dbo] TO "+quoteIdent(readerLogin)+";")

	adapter := New()
	metrics := &m4MetadataMetrics{CatalogReader: adapter, entered: make(chan struct{}, 64)}
	readerSecrets := core.Secrets{"username": readerLogin, "password": readerPassword}
	dispatcher := core.NewDispatcher()
	events := &m4MetadataEvents{}
	events.subscribe(dispatcher)
	service := browse.NewServiceWithLimit(dispatcher, m4MetadataResolver{secrets: readerSecrets}, 8)
	defer service.Close()
	defer adapter.Close()
	service.RegisterReader(core.DriverMSSQL, metrics)
	target := adminTarget
	target.AssetID = core.AssetID("asset-" + database)
	target.Database = database
	target.ConnectUser = readerLogin
	target.CredentialRef = "m4-localdb"
	target.ReadOnly = true
	var browseLatencies, completionLatencies []time.Duration
	var latencyMu sync.Mutex
	record := func(started time.Time, completion bool) {
		latencyMu.Lock()
		if completion {
			completionLatencies = append(completionLatencies, time.Since(started))
		} else {
			browseLatencies = append(browseLatencies, time.Since(started))
		}
		latencyMu.Unlock()
	}
	run := func(current core.Target, session core.SessionID, generation uint64, request browse.BrowseRequest) *browse.BrowseResult {
		t.Helper()
		started := time.Now()
		id, err := service.Start(ctx, current, session, generation, request)
		if err != nil {
			t.Fatal(err)
		}
		terminal := events.waitT(t, id)
		record(started, request.Kind == browse.KindCompletion)
		if terminal.State != string(core.BrowseReady) || terminal.Err != nil {
			t.Fatalf("browse terminal: %+v", terminal)
		}
		result, ok := terminal.Payload.(*browse.BrowseResult)
		if !ok || result.BrowseID != id || result.Target != current || result.Generation != generation {
			t.Fatalf("browse ownership: terminal=%+v result=%+v", terminal, result)
		}
		return result
	}
	explorer := func(current core.Target, generation uint64, request browse.ExplorerRequest, limit, offset int) *browse.BrowseResult {
		t.Helper()
		return run(current, "m4-session", generation, browse.BrowseRequest{Kind: browse.KindExplorer, Explorer: &request, Page: core.Paging{Limit: limit, Offset: offset}})
	}
	complete := func(current core.Target, generation uint64, request browse.CompletionRequest) []sqltext.CompletionItem {
		t.Helper()
		result := run(current, "m4-session", generation, browse.BrowseRequest{Kind: browse.KindCompletion, Completion: &request})
		return result.Suggestions
	}

	generation := uint64(1)
	databases := explorer(target, generation, browse.ExplorerRequest{Kind: browse.ExplorerDatabase}, 200, 0)
	if len(databases.Entries) < 2 {
		t.Fatalf("accessible databases missing: %+v", databases.Entries)
	}
	for _, entry := range databases.Entries {
		if entry.Database == hiddenDatabase {
			t.Fatal("inaccessible database leaked into catalog")
		}
	}
	explorer(target, generation, browse.ExplorerRequest{Kind: browse.ExplorerSchema, Parent: browse.ExplorerEntry{Database: target.Database}}, 100, 0)
	tables := explorer(target, generation, browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: browse.ExplorerEntry{Database: target.Database, Schema: "dbo"}}, 50, 0)
	if len(tables.Entries) != 50 || tables.Page.Total != 120 {
		t.Fatalf("wide table first page rows=%d total=%d", len(tables.Entries), tables.Page.Total)
	}
	tail := explorer(target, generation, browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: browse.ExplorerEntry{Database: target.Database, Schema: "dbo"}}, 50, 10000)
	if len(tail.Entries) != 0 || tail.Page.Total != 120 {
		t.Fatalf("wide table tail rows=%d total=%d", len(tail.Entries), tail.Page.Total)
	}
	for _, offset := range []int{0, 50, 100, 150, 180, 181} {
		page := explorer(target, generation, browse.ExplorerRequest{Kind: browse.ExplorerSearch, Parent: browse.ExplorerEntry{Database: target.Database, Schema: "dbo"}, Search: "wide_"}, 50, offset)
		wantRows := 50
		if offset >= 150 {
			wantRows = max(0, 180-offset)
		}
		if len(page.Entries) != wantRows || page.Page.Total != 180 {
			t.Fatalf("single-database search offset=%d rows=%d total=%d", offset, len(page.Entries), page.Page.Total)
		}
	}
	seen := make(map[string]bool)
	for _, offset := range []int{0, 50, 100, 150, 200} {
		page := explorer(target, generation, browse.ExplorerRequest{Kind: browse.ExplorerSearch, Search: "wide_"}, 50, offset)
		wantRows := 50
		if offset >= 180 {
			wantRows = max(0, 210-offset)
		}
		if len(page.Entries) != wantRows || page.Page.Total != 210 {
			t.Fatalf("cross-database search offset=%d rows=%d total=%d", offset, len(page.Entries), page.Page.Total)
		}
		for i, entry := range page.Entries {
			key := entry.CatalogKey(target.AssetID)
			if seen[key] {
				t.Fatalf("duplicate catalog identity across pages: %s", key)
			}
			seen[key] = true
			if i > 0 && entry.Database < page.Entries[i-1].Database {
				t.Fatalf("cross-database order regressed: %+v", page.Entries)
			}
		}
	}
	if len(seen) != 210 {
		t.Fatalf("cross-database reconciliation rows=%d", len(seen))
	}

	var workers sync.WaitGroup
	errors := make(chan error, 24)
	for tab := 0; tab < 4; tab++ {
		for keystroke := 0; keystroke < 6; keystroke++ {
			workers.Add(1)
			go func(tab, keystroke int) {
				defer workers.Done()
				request := browse.BrowseRequest{Kind: browse.KindCompletion, Completion: &browse.CompletionRequest{List: browse.CompletionRelations, Schema: "dbo", Prefix: fmt.Sprintf("wide_%02d", keystroke)}}
				started := time.Now()
				id, err := service.Start(ctx, target, core.SessionID(fmt.Sprintf("tab-%d", tab)), 1, request)
				if err != nil {
					errors <- err
					return
				}
				terminal, ok := events.wait(id)
				record(started, true)
				if !ok || terminal.State != string(core.BrowseReady) || terminal.Err != nil {
					errors <- fmt.Errorf("tab %d completion: %+v (terminated=%v)", tab, terminal, ok)
				}
			}(tab, keystroke)
		}
	}
	workers.Wait()
	close(errors)
	for err := range errors {
		t.Fatal(err)
	}

	functionRequest := browse.CompletionRequest{List: browse.CompletionFunctions, Schema: "dbo", Prefix: "wide_fn_000"}
	if items := complete(target, generation, functionRequest); len(items) != 1 {
		t.Fatalf("function before revoke: %+v", items)
	}
	exec(databaseDB, "REVOKE EXECUTE ON OBJECT::[dbo].[wide_fn_000] FROM "+quoteIdent(readerLogin)+";")
	generation++
	service.Invalidate("m4-session", target, "")
	if items := complete(target, generation, functionRequest); len(items) != 0 {
		t.Fatalf("function after revoke: %+v", items)
	}
	exec(databaseDB, "GRANT EXECUTE ON OBJECT::[dbo].[wide_fn_000] TO "+quoteIdent(readerLogin)+";")
	generation++
	service.Invalidate("m4-session", target, "")
	if items := complete(target, generation, functionRequest); len(items) != 1 {
		t.Fatalf("function after recover: %+v", items)
	}
	relationRequest := browse.CompletionRequest{List: browse.CompletionRelations, Schema: "revoke_schema", Prefix: "revoke_probe"}
	if items := complete(target, generation, relationRequest); len(items) != 1 {
		t.Fatalf("relation before revoke: %+v", items)
	}
	exec(databaseDB, "REVOKE SELECT ON OBJECT::[revoke_schema].[revoke_probe] FROM "+quoteIdent(readerLogin)+";")
	generation++
	service.Invalidate("m4-session", target, "")
	if items := complete(target, generation, relationRequest); len(items) != 0 {
		t.Fatalf("relation after revoke: %+v", items)
	}
	exec(databaseDB, "GRANT SELECT ON OBJECT::[revoke_schema].[revoke_probe] TO "+quoteIdent(readerLogin)+";")
	generation++
	service.Invalidate("m4-session", target, "")
	if items := complete(target, generation, relationRequest); len(items) != 1 {
		t.Fatalf("relation after recover: %+v", items)
	}

	otherTarget := target
	otherTarget.Database = otherDatabase
	generation++
	otherPage := explorer(otherTarget, generation, browse.ExplorerRequest{Kind: browse.ExplorerSearch, Search: "wide_other"}, 50, 0)
	if len(otherPage.Entries) != 30 || otherPage.Page.Total != 30 {
		t.Fatalf("database switch rows=%d total=%d", len(otherPage.Entries), otherPage.Page.Total)
	}
	for _, entry := range otherPage.Entries {
		if entry.Database != otherDatabase {
			t.Fatalf("database switch retained old scope: %+v", entry)
		}
	}

	for {
		select {
		case <-metrics.entered:
			continue
		default:
		}
		break
	}
	cancelID, err := service.Start(ctx, target, "cancel-session", generation+1, browse.BrowseRequest{Kind: browse.KindExplorer, Explorer: &browse.ExplorerRequest{Kind: browse.ExplorerSearch, Search: "wide_"}, Page: core.Paging{Limit: 200}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-metrics.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("cancellable catalog read did not start")
	}
	service.Cancel(cancelID)
	if terminal := events.waitT(t, cancelID); terminal.State != string(core.BrowseCanceled) || terminal.Payload != nil {
		t.Fatalf("cancellation terminal: %+v", terminal)
	}
	if stats := poolSnapshot(); stats.InUse != 0 {
		t.Fatalf("canceled MSSQL reads remained in use: %+v", stats)
	}

	calls, browseCalls, completionCalls, active, peak := metrics.snapshot()
	if calls == 0 || browseCalls == 0 || completionCalls == 0 || active != 0 || peak > browse.DefaultBrowseConcurrency {
		t.Fatalf("metadata accounting calls=%d browse=%d completion=%d active=%d peak=%d", calls, browseCalls, completionCalls, active, peak)
	}
	summarize := func(values []time.Duration) (first, p50, p95, tail time.Duration) {
		if len(values) == 0 {
			return
		}
		sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
		percentile := func(p float64) time.Duration {
			return values[min(len(values)-1, int(float64(len(values)-1)*p))]
		}
		return values[0], percentile(0.50), percentile(0.95), values[len(values)-1]
	}
	browseFirst, browseP50, browseP95, browseTail := summarize(browseLatencies)
	completionFirst, completionP50, completionP95, completionTail := summarize(completionLatencies)
	t.Logf("LocalDB wide metadata: browseCalls=%d completionCalls=%d peakInFlight=%d browse(first=%s p50=%s p95=%s tail=%s) completion(first=%s p50=%s p95=%s tail=%s) inUseAfterCancel=0", browseCalls, completionCalls, peak, browseFirst, browseP50, browseP95, browseTail, completionFirst, completionP50, completionP95, completionTail)

	adapter.Close()
	closePools()
	var sessions int
	if err := adminDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sys.dm_exec_sessions WHERE login_name = @login`, sql.Named("login", readerLogin)).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if sessions != 0 {
		t.Fatalf("reader sessions remained after pool close: %d", sessions)
	}
}
