package main

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
	"opstool/internal/sqlstore"
)

func TestExplorerContextActionMenus(t *testing.T) {
	d, s := v4TestSession()
	for _, tc := range []struct {
		kind  browse.ExplorerKind
		group bool
		want  []string
	}{
		{browse.ExplorerDatabase, false, []string{"open-database-node", "collapse-subtree", "default-database", "new-query-db", "export-schema"}},
		{browse.ExplorerTable, true, []string{"filter-table-group", "clear-table-filter", "sort-name", "sort-name-desc", "collapse-subtree", "export-schema-bulk"}},
		{browse.ExplorerTable, false, []string{"foreign-keys", "copy-qualified"}},
		{browse.ExplorerView, false, []string{"preview100", "gen-select", "count", "export-csv", "export-xlsx", "read-definition", "view-ddl", "export-definition", "dependencies", "refresh-object"}},
		{browse.ExplorerProcedure, false, []string{"view-ddl", "call-template", "routine-history", "export-definition"}},
		{browse.ExplorerFunction, false, []string{"view-ddl", "call-template", "routine-history", "export-definition"}},
		{browse.ExplorerTrigger, false, []string{"trigger-parent", "read-definition", "export-definition"}},
	} {
		n := &explorerNode{entry: browse.ExplorerEntry{Kind: tc.kind, Name: "fixture", Parent: "owner", TriggerStatus: "disabled"}, asset: "pg1", open: true}
		if tc.group {
			n.entry = browse.ExplorerEntry{}
			n.request = browse.ExplorerRequest{Kind: tc.kind, Search: "fixture"}
		}
		actions := map[string]bool{}
		var index func([]explorerMenuEntry)
		index = func(entries []explorerMenuEntry) {
			for _, item := range entries {
				actions[item.kind] = true
				index(item.children)
			}
		}
		index(d.explorerMenuItems(s, n))
		for _, action := range tc.want {
			if !actions[action] {
				t.Errorf("%s/group=%v missing %s", tc.kind, tc.group, action)
			}
		}
		if tc.kind == browse.ExplorerTrigger && actions["call-template"] {
			t.Fatal("trigger exposed routine execution")
		}
	}
}

func TestExplorerContextDefaultDatabasePreservesExistingTabs(t *testing.T) {
	d, s := v4TestSession()
	path := filepath.Join(t.TempDir(), "assets.json")
	store, err := assets.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	rec := assets.Record{ID: "pg1", Name: "local", Environment: core.EnvTesting, Driver: core.DriverPostgres,
		Host: "127.0.0.1", Port: 5432, Database: "old", CredentialRef: "fixture"}
	if err := store.Save(rec); err != nil {
		t.Fatal(err)
	}
	d.live = &liveWorkbench{assets: store}
	s.assetID, s.queryDatabase = "pg1", ""
	n := &explorerNode{asset: "pg1", entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Database: "next", Name: "next"}}
	d.setExplorerDefaultDatabase(n)
	target, ok := d.liveSQLTarget(s)
	if !ok || target.Database != "old" || s.queryDatabase != "old" {
		t.Fatalf("existing query moved: %+v", target)
	}
	fresh, err := assets.Open(path)
	got, _ := fresh.Get("pg1")
	if err != nil || got.Database != "next" || !d.isExplorerDefaultDatabase(n) {
		t.Fatalf("default %+v err=%v", got, err)
	}
	d.newSession()
	target, ok = d.liveSQLTarget(d.app.currentSession())
	if !ok || target.Database != "next" || s.queryDatabase != "old" {
		t.Fatalf("new query did not use the saved default: %+v", target)
	}
}

func TestExplorerContextRoutineIdentityInHistory(t *testing.T) {
	d, s := v4TestSession()
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	record := assets.Record{ID: "pg1", Name: "PG", Environment: core.EnvTesting, Driver: core.DriverPostgres, Host: "127.0.0.1", Port: 5432, Database: "demo", CredentialRef: "f"}
	if err := store.Save(record); err != nil {
		t.Fatal(err)
	}
	d.live = &liveWorkbench{assets: store}
	d.historyStore = sqlstore.OpenHistory(filepath.Join(t.TempDir(), "history.jsonl"))
	s.assetID, s.queryDatabase = "pg1", "demo"
	n := explorerNode{asset: "pg1", label: "f(int)", entry: browse.ExplorerEntry{Database: "demo", Schema: "public", Kind: browse.ExplorerFunction, Name: "f", OID: 10}}
	_, call, matcher := routineTemplate(sqlident.Postgres, n.entry, "scalar", []routineParameter{{typ: `"pg_catalog"."int4"`}})
	s.routine = &routineDraft{node: n, key: d.routineHistoryKey(&n), invocation: matcher}
	d.beginSQLHistory(s, strings.Replace(call, "NULL", "42", 1))
	d.finishSQLHistory(s, runEvent{status: statusDone})
	d.beginSQLHistory(s, strings.Replace(call, "int4", "int8", 1))
	d.finishSQLHistory(s, runEvent{status: statusDone})
	d.showRoutineHistory(s, &n)
	rows := d.v4BuildHistoryRows(s, wapi.RECT{}, "")
	hits := 0
	for _, row := range rows {
		if row.kind == v4RowHist {
			hits++
		}
	}
	if hits != 1 {
		t.Fatalf("history has %d matches", hits)
	}
	n.entry.OID = 11
	d.showRoutineHistory(s, &n)
	for _, row := range d.v4BuildHistoryRows(s, wapi.RECT{}, "") {
		if row.kind == v4RowHist {
			t.Fatal("history crossed over to a different overload")
		}
	}
}

func TestExplorerContextMaintenanceWaitsForAcceptedTerminal(t *testing.T) {
	d, s := v4TestSession()
	for _, result := range []status{statusFailed, statusCanceled, statusDone} {
		s.runID = "current"
		s.maintenance = &maintenanceRun{runID: s.runID, title: "fixture"}
		d.onRunEvent(runEvent{sessionID: s.id, runID: "old", kind: evtResult, status: statusDone})
		if s.maintenance == nil {
			t.Fatal("old terminal consumed maintenance state")
		}
		d.onRunEvent(runEvent{sessionID: s.id, runID: "current", kind: evtResult, status: result, message: "end"})
		if s.maintenance != nil || (d.app.toast == "fixture成功") != (result == statusDone) {
			t.Fatalf("result=%v toast=%q", result, d.app.toast)
		}
	}
}

type structurePagedFixture struct {
	pages   [][]browse.ExplorerEntry
	offsets []int
}

func (f *structurePagedFixture) Explore(_ context.Context, _ core.Target, _ core.Secrets, _ browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	f.offsets = append(f.offsets, page.Offset)
	page.Total = 3
	return f.pages[len(f.offsets)-1], page, nil
}

func TestExplorerContextStructurePagingCollectsEveryObject(t *testing.T) {
	a, b, c := browse.ExplorerEntry{Name: "a", OID: 1}, browse.ExplorerEntry{Name: "b", OID: 2}, browse.ExplorerEntry{Name: "c", OID: 3}
	f := &structurePagedFixture{pages: [][]browse.ExplorerEntry{{a, b}, {c}}}
	got, err := collectStructureEntries(context.Background(), f, core.Target{AssetID: "fixture"}, nil, browse.ExplorerRequest{})
	if err != nil || !reflect.DeepEqual(got, []browse.ExplorerEntry{a, b, c}) || !reflect.DeepEqual(f.offsets, []int{0, 2}) {
		t.Fatalf("entries=%+v offsets=%+v err=%v", got, f.offsets, err)
	}
	f = &structurePagedFixture{pages: [][]browse.ExplorerEntry{{a, b}, {b}}}
	if _, err := collectStructureEntries(context.Background(), f, core.Target{AssetID: "fixture"}, nil, browse.ExplorerRequest{}); err == nil {
		t.Fatal("duplicate page fabricated complete scope")
	}
}
