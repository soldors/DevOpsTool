//go:build live

package postgres

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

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

func TestM4MetadataLivePostgres(t *testing.T) {
	pg := newV34PG(t, 16)
	target, secrets := pg.target()
	target.AssetID = "asset-m4-metadata-pg"
	target.CredentialRef = "m4-pg"
	otherDatabase := "opstool_m4_other"
	hiddenDatabase := "opstool_m4_hidden"
	pg.exec(t, `CREATE DATABASE `+otherDatabase)
	pg.exec(t, `CREATE DATABASE `+hiddenDatabase)
	t.Cleanup(func() {
		for _, database := range []string{hiddenDatabase, otherDatabase} {
			if _, err := pg.conn.Exec(context.Background(), `DROP DATABASE IF EXISTS `+pgx.Identifier{database}.Sanitize()+` WITH (FORCE)`); err != nil {
				t.Errorf("drop %s: %v", database, err)
			}
		}
		var remaining int
		if err := pg.conn.QueryRow(context.Background(), `SELECT count(*) FROM pg_database WHERE datname = ANY($1)`, []string{otherDatabase, hiddenDatabase}).Scan(&remaining); err != nil {
			t.Errorf("verify database cleanup: %v", err)
		} else if remaining != 0 {
			t.Errorf("%d isolated databases remained after cleanup", remaining)
		}
	})
	adminOther, err := pgx.Connect(context.Background(), pg.dsn(otherDatabase, "postgres", v34AdminPW))
	if err != nil {
		t.Fatal(err)
	}
	defer adminOther.Close(context.Background())
	adminHidden, err := pgx.Connect(context.Background(), pg.dsn(hiddenDatabase, "postgres", v34AdminPW))
	if err != nil {
		t.Fatal(err)
	}
	defer adminHidden.Close(context.Background())

	var wide strings.Builder
	wide.WriteString(`CREATE SCHEMA revoke_schema; GRANT USAGE ON SCHEMA revoke_schema TO v34_ro;
		CREATE TABLE revoke_schema.revoke_probe (id integer); GRANT SELECT ON revoke_schema.revoke_probe TO v34_ro;`)
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&wide, "CREATE TABLE catalog.wide_%03d (id integer, label text);", i)
	}
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&wide, "CREATE VIEW catalog.wide_view_%03d AS SELECT id FROM catalog.wide_%03d;", i, i)
	}
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&wide, "CREATE FUNCTION catalog.wide_fn_%03d(n integer) RETURNS integer LANGUAGE sql AS 'SELECT n';", i)
		wide.WriteString(fmt.Sprintf("REVOKE ALL ON FUNCTION catalog.wide_fn_%03d(integer) FROM PUBLIC; GRANT EXECUTE ON FUNCTION catalog.wide_fn_%03d(integer) TO v34_ro;", i, i))
	}
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&wide, "CREATE PROCEDURE catalog.wide_proc_%03d() LANGUAGE sql AS 'SELECT 1';", i)
	}
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&wide, "CREATE SEQUENCE catalog.wide_seq_%03d; GRANT USAGE, SELECT ON SEQUENCE catalog.wide_seq_%03d TO v34_ro;", i, i)
	}
	wide.WriteString(`GRANT SELECT ON ALL TABLES IN SCHEMA catalog TO v34_ro;`)
	pg.exec(t, wide.String())
	var other strings.Builder
	other.WriteString(`CREATE SCHEMA catalog; GRANT USAGE ON SCHEMA catalog TO v34_ro;`)
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&other, "CREATE TABLE catalog.wide_other_%03d (id integer);", i)
	}
	other.WriteString(`GRANT SELECT ON ALL TABLES IN SCHEMA catalog TO v34_ro;`)
	if _, err := adminOther.Exec(context.Background(), other.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := adminHidden.Exec(context.Background(), `CREATE SCHEMA hidden; CREATE TABLE hidden.wide_hidden (id integer); REVOKE CONNECT ON DATABASE `+hiddenDatabase+` FROM PUBLIC;`); err != nil {
		t.Fatal(err)
	}

	metrics := &m4MetadataMetrics{CatalogReader: New(), entered: make(chan struct{}, 64)}
	dispatcher := core.NewDispatcher()
	events := &m4MetadataEvents{}
	events.subscribe(dispatcher)
	service := browse.NewServiceWithLimit(dispatcher, m4MetadataResolver{secrets: secrets}, 8)
	defer service.Close()
	service.RegisterReader(core.DriverPostgres, metrics)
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
		id, err := service.Start(context.Background(), current, session, generation, request)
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

	v34WaitNoConnections(t, pg)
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
	tables := explorer(target, generation, browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: browse.ExplorerEntry{Database: target.Database, Schema: "catalog"}}, 50, 0)
	if len(tables.Entries) != 50 || tables.Page.Total != 124 {
		t.Fatalf("wide table first page rows=%d total=%d", len(tables.Entries), tables.Page.Total)
	}
	tail := explorer(target, generation, browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: browse.ExplorerEntry{Database: target.Database, Schema: "catalog"}}, 50, 10000)
	if len(tail.Entries) != 0 || tail.Page.Total != 124 {
		t.Fatalf("wide table tail rows=%d total=%d", len(tail.Entries), tail.Page.Total)
	}
	for _, offset := range []int{0, 50, 100, 150, 180, 181} {
		page := explorer(target, generation, browse.ExplorerRequest{Kind: browse.ExplorerSearch, Parent: browse.ExplorerEntry{Database: target.Database, Schema: "catalog"}, Search: "wide_"}, 50, offset)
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
		if len(page.Entries) != wantRows {
			t.Fatalf("cross-database search offset=%d rows=%d want=%d", offset, len(page.Entries), wantRows)
		}
		if offset < 180 && page.Page.Total != -1 {
			t.Fatalf("full cross-database page must report unknown total: %+v", page.Page)
		}
		if offset >= 180 && page.Page.Total != 210 {
			t.Fatalf("cross-database tail total=%d", page.Page.Total)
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
				request := browse.BrowseRequest{Kind: browse.KindCompletion, Completion: &browse.CompletionRequest{List: browse.CompletionRelations, Schema: "catalog", Prefix: fmt.Sprintf("wide_%02d", keystroke)}}
				started := time.Now()
				id, err := service.Start(context.Background(), target, core.SessionID(fmt.Sprintf("tab-%d", tab)), 1, request)
				if err != nil {
					errors <- err
					return
				}
				terminal, ok := events.wait(id)
				record(started, true)
				if !ok || terminal.State != string(core.BrowseReady) || terminal.Err != nil {
					errors <- fmt.Errorf("tab %d completion: %+v (terminated=%v)", tab, terminal, ok)
					return
				}
			}(tab, keystroke)
		}
	}
	workers.Wait()
	close(errors)
	for err := range errors {
		t.Fatal(err)
	}

	functionRequest := browse.CompletionRequest{List: browse.CompletionFunctions, Schema: "catalog", Prefix: "wide_fn_000"}
	if items := complete(target, generation, functionRequest); len(items) != 1 {
		t.Fatalf("function before revoke: %+v", items)
	}
	pg.exec(t, `REVOKE EXECUTE ON FUNCTION catalog.wide_fn_000(integer) FROM v34_ro`)
	generation++
	service.Invalidate("m4-session", target, "")
	if items := complete(target, generation, functionRequest); len(items) != 0 {
		t.Fatalf("function after revoke: %+v", items)
	}
	pg.exec(t, `GRANT EXECUTE ON FUNCTION catalog.wide_fn_000(integer) TO v34_ro`)
	generation++
	service.Invalidate("m4-session", target, "")
	if items := complete(target, generation, functionRequest); len(items) != 1 {
		t.Fatalf("function after recover: %+v", items)
	}
	relationRequest := browse.CompletionRequest{List: browse.CompletionRelations, Schema: "revoke_schema", Prefix: "revoke_probe"}
	if items := complete(target, generation, relationRequest); len(items) != 1 {
		t.Fatalf("relation before revoke: %+v", items)
	}
	pg.exec(t, `REVOKE SELECT ON revoke_schema.revoke_probe FROM v34_ro`)
	generation++
	service.Invalidate("m4-session", target, "")
	if items := complete(target, generation, relationRequest); len(items) != 0 {
		t.Fatalf("relation after revoke: %+v", items)
	}
	pg.exec(t, `GRANT SELECT ON revoke_schema.revoke_probe TO v34_ro`)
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

	cancelTarget := target
	generation++
	for {
		select {
		case <-metrics.entered:
			continue
		default:
		}
		break
	}
	cancelRequest := browse.BrowseRequest{Kind: browse.KindExplorer, Explorer: &browse.ExplorerRequest{Kind: browse.ExplorerSearch, Search: "wide_"}, Page: core.Paging{Limit: 200}}
	cancelID, err := service.Start(context.Background(), cancelTarget, "cancel-session", generation, cancelRequest)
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
	v34WaitNoConnections(t, pg)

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
	t.Logf("PG16 wide metadata: browseCalls=%d completionCalls=%d peakInFlight=%d browse(first=%s p50=%s p95=%s tail=%s) completion(first=%s p50=%s p95=%s tail=%s) finalConnections=0", browseCalls, completionCalls, peak, browseFirst, browseP50, browseP95, browseTail, completionFirst, completionP50, completionP95, completionTail)
}
