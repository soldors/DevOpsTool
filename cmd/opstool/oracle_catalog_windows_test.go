package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
)

type oracleFieldReader struct{ core.CatalogReader }

func (oracleFieldReader) Complete(_ context.Context, target core.Target, _ core.Secrets, req browse.CompletionRequest) ([]sqltext.CompletionItem, error) {
	if target.Database == "HISEMR" && req.List == browse.CompletionColumns && req.Table == "BIZ_VISIT_INFO" {
		return []sqltext.CompletionItem{{Name: "VISIT_NO", Kind: sqltext.CompletionColumn, Detail: "VARCHAR2"}}, nil
	}
	return nil, nil
}
func TestOracleCatalogAndWhereFields(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "ora", Name: "fixture", Environment: core.EnvTesting, Driver: core.DriverOracle, Host: "localhost", Port: 1521, Database: "HISEMR", CredentialRef: "fixture", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	results := make(chan core.Event, 8)
	dispatcher := core.NewDispatcher()
	defer dispatcher.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventBrowse && core.BrowseState(ev.State).Terminal() {
			results <- ev
		}
	})()
	catalog := browse.NewService(dispatcher, v7CatalogCredentials{})
	catalog.RegisterReader(core.DriverOracle, oracleFieldReader{})
	defer catalog.Close()
	d.live = &liveWorkbench{ctx: context.Background(), assets: store, catalog: catalog}
	s.assetID, s.queryDatabase = "ora", "HISEMR"
	e := s.explorerState()
	root := &explorerNode{id: explorerRootID("ora"), asset: "ora", loaded: true, open: true}
	e.nodes[root.id] = root
	for i := 0; i < 30; i++ {
		name := "OWNER" + itoa(i)
		root.children = append(root.children, name)
		e.nodes[name] = &explorerNode{id: name, asset: "ora", entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Schema: name, Name: name, Database: "HISEMR"}}
	}
	e.nodes["table"] = &explorerNode{asset: "ora", entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Name: "BIZ_VISIT_INFO", Schema: "OWNER0"}}
	items := d.toolPopupItems("db")
	if len(items) != 31 || items[1].value != "OWNER0" || items[30].disabled {
		t.Fatalf("unexpected schema menu: %+v", items)
	}
	d.toolPopup = toolPopup{open: true, kind: "db", items: items}
	d.toolPopup.scrollDB(100)
	if d.toolPopup.firstRow != len(items)-databaseMenuRows {
		t.Fatal("last schema inaccessible")
	}
	d.toolPopupChoose(30)
	target, _ := d.liveSQLTarget(s)
	if target.Database != "HISEMR" || target.Schema != "OWNER29" {
		t.Fatalf("target=%+v", target)
	}
	d.toolPopup = toolPopup{open: true, kind: "db", items: items}
	d.toolPopupChoose(0)
	if s.ctxSchema != "" || s.queryDatabase != "HISEMR" {
		t.Fatal("default schema")
	}
	text := "SELECT * FROM BIZ_VISIT_INFO where visi"
	pane.SetText(text)
	pane.SetCaret(len(text))
	d.updateSQLCompletion(s, pane, true)
	for i := 0; i < 2; i++ {
		select {
		case ev := <-results:
			d.onLiveBrowse(ev)
		case <-time.After(3 * time.Second):
			t.Fatalf("missing metadata, view=%+v", d.sqlCompletion.view)
		}
	}
	v := d.sqlCompletion.view
	if !d.completionPopup.open || v == nil || len(v.labels) == 0 || v.items[v.labels[0]].Name != "VISIT_NO" {
		t.Fatalf("expected VISIT_NO: %+v", v)
	}
}

func TestOracleSchemaPopupAsync(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.assets[0].driver = "Oracle"
	s.queryDatabase = "HISEMR"
	e := s.explorerState()
	id := explorerRootID(s.assetID)
	root := &explorerNode{id: id, asset: s.assetID, load: "fetch", request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}}
	e.nodes[id] = root
	e.pending[root.load] = explorerLoad{node: id, cancel: func() {}}
	d.toolPopup = toolPopup{open: true, kind: "db", items: d.toolPopupItems("db")}
	if len(d.toolPopup.items) != 2 || !d.toolPopup.items[1].disabled {
		t.Fatal("missing loading state")
	}
	d.onExplorerBrowse(s, core.Event{ID: "fetch", Payload: &browse.BrowseResult{Entries: []browse.ExplorerEntry{{Kind: browse.ExplorerSchema, Name: "ICSHIS6", Schema: "ICSHIS6", Database: "HISEMR"}}, Page: core.Paging{Total: 1}}})
	items := d.toolPopup.items
	if len(items) != 2 || items[1].disabled || items[1].value != "ICSHIS6" {
		t.Fatalf("menu after load: %+v", items)
	}
	root.load = "retry"
	e.pending[root.load] = explorerLoad{node: id, cancel: func() {}}
	d.onExplorerBrowse(s, core.Event{ID: "retry", Err: core.NewError(core.ErrAddress, "browse", "offline", nil)})
	items = d.toolPopup.items
	if !items[len(items)-1].loadSchemas {
		t.Fatal("failed schema fetch must offer retry")
	}
}

func TestOracleQuotedCompletionSources(t *testing.T) {
	for _, tc := range []struct{ sql, owner, table string }{
		{"select * from app.biz_visit_info a where a.vis", "APP", "BIZ_VISIT_INFO"},
		{"select * from \"MixedOwner\".\"MixedTable\" a where a.vis", "MixedOwner", "MixedTable"},
	} {
		ctx, ok := detectCompletionContext(tc.sql, len(tc.sql), sqltext.DialectOracle)
		src := ctx.CompletionSources()
		if !ok || len(src) != 1 || src[0].Schema != tc.owner || src[0].Table != tc.table {
			t.Fatalf("%s sources=%v", tc.sql, src)
		}
	}
}
