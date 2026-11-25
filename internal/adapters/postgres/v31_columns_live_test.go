//go:build live && windows

package postgres

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestV31C31Columns(t *testing.T) {
	f := newV31CatalogFixture(t)
	t.Run("C3131", func(t *testing.T) { testV31C3131(t, f) })
	t.Run("C3132", func(t *testing.T) { testV31C3132(t, f) })
	t.Run("C3133", func(t *testing.T) { testV31C3133(t, f) })
	t.Run("C3134", func(t *testing.T) { testV31C3134(t, f) })
	t.Run("C3135", func(t *testing.T) { testV31C3135(t, f) })
	t.Run("C3136", func(t *testing.T) { testV31C3136(t, f) })
	t.Run("C3137", func(t *testing.T) { testV31C3137(t, f) })
	t.Run("C3138", func(t *testing.T) { testV31C3138(t, f) })
	t.Run("C3139", func(t *testing.T) { testV31C3139(t, f) })
	t.Run("C3140", func(t *testing.T) { testV31C3140(t, f) })
}

func testV31C3131(t *testing.T, f *v31CatalogFixture) {
	want := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 11, 12}
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		rows, page, err := New().Columns(context.Background(), target, secrets, v31Database, "v31_alpha", "typical", core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		got := make([]int, len(rows))
		for i := range rows {
			got[i] = rows[i].Position
		}
		if !reflect.DeepEqual(got, want) || page.Total != int64(len(want)) {
			t.Fatalf("PG%d ordinals=%v page=%+v want=%v", major, got, page, want)
		}
		t.Logf("PG%d column_ordinals=%v dropped_gap=10", major, got)
	}
}

func testV31C3132(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		a := New()
		a.ReadOnlySession = true
		snap, err := a.RunQuery(context.Background(), target, secrets, `SELECT 1 AS dup, 2 AS dup`, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Columns) != 2 || snap.Columns[0].Name != "dup" || snap.Columns[1].Name != "dup" || snap.Rows[0][0].Text != "1" || snap.Rows[0][1].Text != "2" {
			t.Fatalf("PG%d duplicate labels=%+v rows=%+v", major, snap.Columns, snap.Rows)
		}
		t.Logf("PG%d duplicate_column_labels=dup,dup values=1,2", major)
	}
}

func testV31C3133(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		a := New()
		columns, _, err := a.Columns(context.Background(), target, secrets, v31Database, "v31_alpha", "typical", core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		byName := make(map[string]core.ColumnInfo)
		for _, col := range columns {
			byName[col.Name] = col
		}
		if byName["id"].Nullable || !byName["amount"].Nullable {
			t.Fatalf("PG%d nullable metadata id=%+v amount=%+v", major, byName["id"], byName["amount"])
		}
		a.ReadOnlySession = true
		snap, err := a.RunQuery(context.Background(), target, secrets, `SELECT id, amount FROM v31_alpha.typical WHERE id=2`, 10)
		if err != nil {
			t.Fatal(err)
		}
		cell := snap.Rows[0][1]
		if cell.Value != nil || cell.Text != "" {
			t.Fatalf("PG%d SQL NULL cell=%+v", major, cell)
		}
		t.Logf("PG%d metadata_nullable=true sql_null_value=nil text_empty=true", major)
	}
}

func testV31C3134(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		a := New()
		columns, _, err := a.Columns(context.Background(), target, secrets, v31Database, "v31_alpha", "typical", core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		names := make(map[string]bool)
		for _, col := range columns {
			names[col.Name] = true
		}
		if !names[`带"引号`] || !names["换\n行"] {
			t.Fatalf("PG%d quoted names missing: %v", major, names)
		}
		a.ReadOnlySession = true
		snap, err := a.RunQuery(context.Background(), target, secrets, `SELECT "带""引号", "换`+"\n"+`行" FROM v31_alpha.typical WHERE id=9007199254740993`, 10)
		if err != nil {
			t.Fatal(err)
		}
		if snap.Columns[0].Name != `带"引号` || snap.Columns[1].Name != "换\n行" || snap.Rows[0][0].Text != "quote" || snap.Rows[0][1].Text != "line" {
			t.Fatalf("PG%d quoted result columns=%+v row=%+v", major, snap.Columns, snap.Rows)
		}
		t.Logf("PG%d quoted_and_newline_names=preserved", major)
	}
}

type v31BrowseResolver struct{ secrets core.Secrets }

func (r v31BrowseResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return r.secrets, nil
}

type v31EventLog struct {
	mu sync.Mutex
	ev []core.Event
}

func (l *v31EventLog) add(ev core.Event) {
	l.mu.Lock()
	l.ev = append(l.ev, ev)
	l.mu.Unlock()
}

func (l *v31EventLog) snapshot() []core.Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]core.Event(nil), l.ev...)
}

func (l *v31EventLog) terminal(id core.BrowseID) (core.Event, bool) {
	for _, ev := range l.snapshot() {
		if ev.ID == string(id) && core.BrowseState(ev.State).Terminal() {
			return ev, true
		}
	}
	return core.Event{}, false
}

func v31WaitBrowse(t *testing.T, log *v31EventLog, id core.BrowseID) core.Event {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ev, ok := log.terminal(id); ok {
			return ev
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("browse %s did not finish: %+v", id, log.snapshot())
	return core.Event{}
}

type v31SlowRelations struct {
	core.CatalogReader
	delay        time.Duration
	ignoreCancel bool
	started      chan struct{}
	mu           sync.Mutex
	calls        int
}

func (r *v31SlowRelations) Relations(ctx context.Context, target core.Target, secrets core.Secrets, database, schema string, page core.Paging) ([]core.RelationInfo, core.Paging, error) {
	r.mu.Lock()
	r.calls++
	first := r.calls == 1
	r.mu.Unlock()
	if first {
		close(r.started)
		if r.ignoreCancel {
			time.Sleep(r.delay)
			return nil, core.Paging{}, ctx.Err()
		}
		select {
		case <-time.After(r.delay):
			return r.CatalogReader.Relations(ctx, target, secrets, database, schema, page)
		case <-ctx.Done():
			return nil, core.Paging{}, ctx.Err()
		}
	}
	return r.CatalogReader.Relations(ctx, target, secrets, database, schema, page)
}

func v31BrowseService(t *testing.T, f *v31CatalogFixture, major int, reader core.CatalogReader) (*core.Dispatcher, *browse.Service, *v31EventLog, core.Target) {
	t.Helper()
	events := core.NewDispatcher()
	log := &v31EventLog{}
	events.Subscribe(log.add)
	target, secrets := f.target(major, "postgres", v31AdminPassword)
	target.CredentialRef = "v31"
	s := browse.NewService(events, v31BrowseResolver{secrets: secrets})
	s.RegisterReader(core.DriverPostgres, reader)
	t.Cleanup(s.Close)
	return events, s, log, target
}

func testV31C3135(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		slow := &v31SlowRelations{CatalogReader: New(), delay: 2 * time.Second, started: make(chan struct{})}
		_, s, log, target := v31BrowseService(t, f, major, slow)
		id, err := s.Start(context.Background(), target, "sess", 1, browse.BrowseRequest{Kind: browse.KindRelations, Schema: "v31_alpha"})
		if err != nil {
			t.Fatal(err)
		}
		<-slow.started
		s.Cancel(id)
		term := v31WaitBrowse(t, log, id)
		if term.State != string(core.BrowseCanceled) || term.Payload != nil {
			t.Fatalf("PG%d canceled browse=%+v", major, term)
		}
		s.RegisterReader(core.DriverPostgres, New())
		retry, err := s.Start(context.Background(), target, "sess", 2, browse.BrowseRequest{Kind: browse.KindRelations, Schema: "v31_alpha"})
		if err != nil {
			t.Fatal(err)
		}
		ready := v31WaitBrowse(t, log, retry)
		if ready.State != string(core.BrowseReady) || ready.Payload == nil {
			t.Fatalf("PG%d retry=%+v", major, ready)
		}
		t.Logf("PG%d slow_page_canceled=true retry_ready=true", major)
	}
}

func testV31C3136(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		slow := &v31SlowRelations{CatalogReader: New(), delay: 250 * time.Millisecond, ignoreCancel: true, started: make(chan struct{})}
		_, s, log, target := v31BrowseService(t, f, major, slow)
		oldID, err := s.Start(context.Background(), target, "sess", 1, browse.BrowseRequest{Kind: browse.KindRelations, Schema: "v31_alpha"})
		if err != nil {
			t.Fatal(err)
		}
		<-slow.started
		s.RegisterReader(core.DriverPostgres, New())
		newID, err := s.Start(context.Background(), target, "sess", 2, browse.BrowseRequest{Kind: browse.KindRelations, Schema: "v31_alpha"})
		if err != nil {
			t.Fatal(err)
		}
		newTerm := v31WaitBrowse(t, log, newID)
		if newTerm.State != string(core.BrowseReady) || newTerm.Payload == nil {
			t.Fatalf("PG%d new browse=%+v", major, newTerm)
		}
		if _, ok := log.terminal(oldID); ok {
			t.Fatalf("PG%d old browse completed before new result", major)
		}
		oldTerm := v31WaitBrowse(t, log, oldID)
		if oldTerm.State != string(core.BrowseCanceled) || oldTerm.Payload != nil {
			t.Fatalf("PG%d old browse=%+v", major, oldTerm)
		}
		t.Logf("PG%d new_ready_before_old_cancel=true stale_payload=nil", major)
	}
}

func testV31C3137(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		read := func(schema string) (uint32, []string) {
			var oid uint32
			var labels []string
			if err := f.conn(t, major).QueryRow(context.Background(), `SELECT t.oid, array_agg(e.enumlabel::text ORDER BY e.enumsortorder)
				FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid=t.typnamespace
				JOIN pg_catalog.pg_enum e ON e.enumtypid=t.oid
				WHERE n.nspname=$1 AND t.typname='status_enum' GROUP BY t.oid`, schema).Scan(&oid, &labels); err != nil {
				t.Fatal(err)
			}
			return oid, labels
		}
		aOID, aLabels := read("v31_alpha")
		bOID, bLabels := read("v31_beta")
		if aOID == bOID || !reflect.DeepEqual(aLabels, []string{"up", "down"}) || !reflect.DeepEqual(bLabels, []string{"ready", "busy", "failed"}) {
			t.Fatalf("PG%d enums alpha=%d/%v beta=%d/%v", major, aOID, aLabels, bOID, bLabels)
		}
		t.Logf("PG%d enum_alpha_oid=%d labels=%v enum_beta_oid=%d labels=%v", major, aOID, aLabels, bOID, bLabels)
	}
}

func testV31C3138(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		slow := &v31SlowRelations{CatalogReader: New(), delay: 250 * time.Millisecond, ignoreCancel: true, started: make(chan struct{})}
		_, s, log, target := v31BrowseService(t, f, major, slow)
		valid, err := s.Start(context.Background(), target, "sess", 1, browse.BrowseRequest{Kind: browse.KindRelations, Database: v31Database, Schema: "v31_alpha"})
		if err != nil {
			t.Fatal(err)
		}
		<-slow.started
		s.RegisterReader(core.DriverPostgres, New())
		missing, err := s.Start(context.Background(), target, "sess", 2, browse.BrowseRequest{Kind: browse.KindSchemas, Database: "v31_missing"})
		if err != nil {
			t.Fatal(err)
		}
		oldTerm := v31WaitBrowse(t, log, valid)
		missingTerm := v31WaitBrowse(t, log, missing)
		if oldTerm.Payload != nil || missingTerm.State != string(core.BrowseFailed) || missingTerm.Err == nil || missingTerm.Err.Kind != core.ErrNotFound || missingTerm.Payload != nil {
			t.Fatalf("PG%d switch old=%+v missing=%+v", major, oldTerm, missingTerm)
		}
		retry, err := s.Start(context.Background(), target, "sess", 3, browse.BrowseRequest{Kind: browse.KindSchemas, Database: v31Database})
		if err != nil {
			t.Fatal(err)
		}
		if term := v31WaitBrowse(t, log, retry); term.State != string(core.BrowseReady) {
			t.Fatalf("PG%d valid retry=%+v", major, term)
		}
		t.Logf("PG%d database_switch old_payload=nil missing=not-found retry_ready=true", major)
	}
}

func testV31C3139(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		var one int
		err := f.conn(t, major).QueryRow(context.Background(), `SELECT 1, 2`).Scan(&one)
		classified := classify(err, "postgres.catalog", core.Secrets{"password": v31AdminPassword})
		if classified == nil || classified.Kind != core.ErrInternal || strings.Contains(classified.Error(), v31AdminPassword) {
			t.Fatalf("PG%d scan mismatch classification=%+v", major, classified)
		}
		t.Logf("PG%d multi_column_scan_mismatch=ErrInternal secret_scrubbed=true", major)
	}
}

func testV31C3140(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		_, s, log, target := v31BrowseService(t, f, major, New())
		start := func(generation uint64) *browse.BrowseResult {
			id, err := s.Start(context.Background(), target, "sess", generation, browse.BrowseRequest{Kind: browse.KindRelations, Database: v31Database, Schema: "v31_alpha", Page: core.Paging{Limit: 3}})
			if err != nil {
				t.Fatal(err)
			}
			term := v31WaitBrowse(t, log, id)
			if term.State != string(core.BrowseReady) {
				t.Fatalf("PG%d generation %d=%+v", major, generation, term)
			}
			return term.Payload.(*browse.BrowseResult)
		}
		oldPage := start(1)
		if _, err := f.conn(t, major).Exec(context.Background(), `CREATE TABLE `+QuoteQualified("v31_alpha", "aaa_new")+`(id integer)`); err != nil {
			t.Fatal(err)
		}
		newPage := start(2)
		oldKeys := make(map[string]string)
		for _, identity := range oldPage.Identities {
			oldKeys[identity.Name] = identity.Key
		}
		matched := 0
		for _, identity := range newPage.Identities {
			if key, ok := oldKeys[identity.Name]; ok {
				matched++
				if identity.Key != key {
					t.Fatalf("PG%d identity changed for %s: %q / %q", major, identity.Name, key, identity.Key)
				}
			}
		}
		if matched == 0 || len(oldPage.Identities) != len(oldPage.Relations) || len(newPage.Identities) != len(newPage.Relations) {
			t.Fatalf("PG%d identity coverage old=%+v new=%+v matched=%d", major, oldPage.Identities, newPage.Identities, matched)
		}
		t.Logf("PG%d old_page=%d new_page=%d stable_matches=%d first_key=%q", major, len(oldPage.Relations), len(newPage.Relations), matched, newPage.Identities[0].Key)
	}
}
