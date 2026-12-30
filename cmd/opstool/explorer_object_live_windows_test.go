package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	"opstool/internal/core/credentials"
	"opstool/internal/core/sqlident"
	"opstool/internal/editor"
	"opstool/internal/sqlstore"
)

type explorerObjectFixture interface {
	browse.ExplorerCatalogReader
	browse.ObjectActionRunner
	core.QueryRunner
	StreamQuery(context.Context, core.Target, core.Secrets, string, func([]string, []string) error) (int, error)
}

func verifyLiveObjectMenus(t *testing.T, db explorerObjectFixture, target core.Target, secret core.Secrets, exec func(string)) {
	t.Helper()
	dialect := string(target.Driver)
	exec("CREATE TABLE source.menu_items (id int PRIMARY KEY, payload int); CREATE TABLE source.menu_events (id int); INSERT INTO source.menu_items (id) VALUES (1);")
	exec("CREATE VIEW source.menu_view AS SELECT id FROM source.menu_items;")
	var updateFn, updateTrigger, triggerDDL string
	if dialect == sqlident.MSSQL {
		exec("CREATE FUNCTION source.menu_value(@x int) RETURNS int AS BEGIN RETURN @x + 1; END;")
		updateFn = "ALTER FUNCTION source.menu_value(@x int) RETURNS int AS BEGIN RETURN @x + 2; END;"
		triggerDDL = "CREATE TRIGGER source.menu_trigger ON source.menu_items AFTER INSERT AS INSERT INTO source.menu_events SELECT id FROM inserted;"
		updateTrigger = "ALTER TRIGGER source.menu_trigger ON source.menu_items AFTER INSERT AS INSERT INTO source.menu_events SELECT id+100 FROM inserted;"
	} else {
		exec("CREATE FUNCTION source.menu_value(x integer) RETURNS integer LANGUAGE sql AS $$ SELECT x + 1 $$;")
		exec("CREATE FUNCTION source.menu_value(x text) RETURNS text LANGUAGE sql AS $$ SELECT x || '!' $$;")
		exec("CREATE FUNCTION source.menu_trigger_body() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO source.menu_events VALUES (NEW.id); RETURN NEW; END; $$;")
		exec("CREATE FUNCTION source.menu_other_body() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO source.menu_events VALUES (NEW.id+100); RETURN NEW; END; $$;")
		updateFn = "CREATE OR REPLACE FUNCTION source.menu_value(x integer) RETURNS integer LANGUAGE sql AS $$ SELECT x + 2 $$;"
		triggerDDL = "CREATE TRIGGER menu_trigger AFTER INSERT ON source.menu_items FOR EACH ROW EXECUTE FUNCTION source.menu_trigger_body();"
		updateTrigger = "CREATE TRIGGER menu_trigger AFTER INSERT ON source.menu_items FOR EACH ROW EXECUTE FUNCTION source.menu_other_body();"
	}
	exec(triggerDDL)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	scope := browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: target.Database, Schema: "source"}
	lookup := func(kind browse.ExplorerKind, name string) browse.ExplorerEntry {
		t.Helper()
		rows, _, err := db.Explore(ctx, target, secret, browse.ExplorerRequest{Kind: kind, Parent: scope, Search: name}, core.Paging{Limit: 25})
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.Name == name && (kind != browse.ExplorerFunction || !strings.Contains(row.Signature, "text")) {
				return row
			}
		}
		t.Fatalf("%s %q missing: %+v", kind, name, rows)
		return browse.ExplorerEntry{}
	}
	writable := target
	writable.ReadOnly = false
	run := func(e browse.ExplorerEntry, a browse.ObjectAction) {
		t.Helper()
		a.Entry = e
		if _, err := db.RunObjectAction(ctx, writable, secret, a); err != nil {
			t.Fatalf("%s %s %s: %v", dialect, e.Name, a.Verb, err)
		}
	}
	scalar := func(query, expected string) {
		t.Helper()
		s, err := db.RunQuery(ctx, target, secret, query, 5)
		if err != nil || len(s.Rows) != 1 || len(s.Rows[0]) != 1 || s.Rows[0][0].Text != expected {
			t.Fatalf("%s: %s expected %s, got %+v (%v)", dialect, query, expected, s, err)
		}
	}
	readDefinition := func(e browse.ExplorerEntry) string {
		t.Helper()
		rows, _, err := db.Explore(ctx, target, secret, browse.ExplorerRequest{Kind: browse.ExplorerDefinition, Parent: e}, core.Paging{Limit: 1})
		if err != nil || len(rows) != 1 {
			t.Fatalf("definition %s: %+v %v", e.Name, rows, err)
		}
		return rows[0].Detail
	}
	table := lookup(browse.ExplorerTable, "menu_items")
	verifyObjectMenuNativeDispatch(t, target, secret, table, lookup(browse.ExplorerView, "menu_view"),
		lookup(browse.ExplorerFunction, "menu_value"), lookup(browse.ExplorerTrigger, "menu_trigger"))
	scalar("SELECT payload FROM source.menu_items WHERE id=1", "11")
	if _, err := db.RunObjectAction(ctx, target, secret, browse.ObjectAction{Entry: table, Verb: "truncate"}); !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("read-only target allowed truncate: %v", err)
	}
	run(table, browse.ObjectAction{Verb: "add-column", Column: "memo", ColumnType: "varchar(40)"})
	run(table, browse.ObjectAction{Verb: "rename-column", Column: "memo", Name: "notes"})
	if def := readDefinition(table); !strings.Contains(def, "notes") {
		t.Fatalf("new column did not appear in DDL: %s", def)
	}
	run(table, browse.ObjectAction{Verb: "drop-column", Column: "notes"})
	run(table, browse.ObjectAction{Verb: "clone", Name: "menu_copy", WithData: true})
	copy := lookup(browse.ExplorerTable, "menu_copy")
	scalar("SELECT COUNT(*) FROM source.menu_copy", "1")
	run(copy, browse.ObjectAction{Verb: "rename", Name: "menu_renamed"})
	copy = lookup(browse.ExplorerTable, "menu_renamed")
	run(copy, browse.ObjectAction{Verb: "truncate"})
	scalar("SELECT COUNT(*) FROM source.menu_renamed", "0")
	run(copy, browse.ObjectAction{Verb: "drop"})
	if _, err := db.RunObjectAction(ctx, writable, secret, browse.ObjectAction{Entry: copy, Verb: "truncate"}); err == nil {
		t.Fatal("stale table identity was accepted")
	}

	view := lookup(browse.ExplorerView, "menu_view")
	_, outbound, _ := explorerObjectDependencies(dialect, view)
	found := false
	_, err := db.StreamQuery(ctx, target, secret, outbound, func(_, row []string) error {
		if len(row) > 1 && (row[1] == "menu_items" || strings.HasPrefix(row[1], "source.menu_items.")) {
			found = true
		}
		return nil
	})
	if err != nil || !found {
		t.Fatalf("%s view dependency was not backed by catalog data: %v", dialect, err)
	}
	scalar("SELECT id FROM source.menu_view", "1")
	viewDDL := readDefinition(view)
	run(view, browse.ObjectAction{Verb: "replace", Original: viewDDL, Definition: "CREATE VIEW source.menu_view AS SELECT id+9 AS id FROM source.menu_items;"})
	scalar("SELECT id FROM source.menu_view", "10")
	if _, err := db.RunObjectAction(ctx, writable, secret, browse.ObjectAction{Entry: view, Verb: "replace", Original: viewDDL, Definition: viewDDL}); err == nil {
		t.Fatal("stale view definition was accepted")
	}
	if dialect == sqlident.MSSQL {
		run(view, browse.ObjectAction{Verb: "refresh"})
	} else {
		exec("CREATE MATERIALIZED VIEW source.menu_mat AS SELECT count(*) AS n FROM source.menu_items;")
		mv := lookup(browse.ExplorerView, "menu_mat")
		exec("INSERT INTO source.menu_items (id) VALUES(7);")
		run(mv, browse.ObjectAction{Verb: "refresh"})
		scalar("SELECT n FROM source.menu_mat", "2")
		run(mv, browse.ObjectAction{Verb: "drop"})
	}
	run(view, browse.ObjectAction{Verb: "rename", Name: "menu_view2"})
	run(lookup(browse.ExplorerView, "menu_view2"), browse.ObjectAction{Verb: "drop"})

	fn := lookup(browse.ExplorerFunction, "menu_value")
	scalar("SELECT source.menu_value(41)", "42")
	run(fn, browse.ObjectAction{Verb: "replace", Original: readDefinition(fn), Definition: updateFn})
	scalar("SELECT source.menu_value(41)", "43")
	run(fn, browse.ObjectAction{Verb: "clone", Name: "menu_value_copy"})
	scalar("SELECT source.menu_value_copy(41)", "43")
	run(lookup(browse.ExplorerFunction, "menu_value_copy"), browse.ObjectAction{Verb: "drop"})
	run(fn, browse.ObjectAction{Verb: "rename", Name: "menu_value2"})
	scalar("SELECT source.menu_value2(41)", "43")
	if dialect == sqlident.Postgres {
		scalar("SELECT source.menu_value('a'::text)", "a!")
	}
	run(lookup(browse.ExplorerFunction, "menu_value2"), browse.ObjectAction{Verb: "drop"})

	trg := lookup(browse.ExplorerTrigger, "menu_trigger")
	run(trg, browse.ObjectAction{Verb: "disable"})
	exec("INSERT INTO source.menu_items (id) VALUES(2);")
	scalar("SELECT COUNT(*) FROM source.menu_events WHERE id=2", "0")
	run(trg, browse.ObjectAction{Verb: "replace", Original: readDefinition(trg), Definition: updateTrigger})
	exec("INSERT INTO source.menu_items (id) VALUES(3);")
	scalar("SELECT COUNT(*) FROM source.menu_events WHERE id IN (3,103)", "0")
	run(trg, browse.ObjectAction{Verb: "enable"})
	exec("INSERT INTO source.menu_items (id) VALUES(4);")
	scalar("SELECT COUNT(*) FROM source.menu_events WHERE id=104", "1")
	run(trg, browse.ObjectAction{Verb: "rename", Name: "menu_trigger2"})
	run(lookup(browse.ExplorerTrigger, "menu_trigger2"), browse.ObjectAction{Verb: "drop"})
	exec("INSERT INTO source.menu_items (id) VALUES(5);")
	scalar("SELECT COUNT(*) FROM source.menu_events WHERE id IN (5,105)", "0")
}

func verifyObjectMenuNativeDispatch(t *testing.T, target core.Target, secrets core.Secrets, table, view, fn, trigger browse.ExplorerEntry) {
	t.Helper()
	d, owner := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd, d.instance = v22CreateParent(t), wapi.GetModuleHandleW("")
	lib, err := editor.Load()
	if err != nil {
		t.Fatal(err)
	}
	d.editorLib, d.panes = lib, make(map[int]*editor.Pane)
	t.Cleanup(d.releaseAllPanes)
	t.Cleanup(d.closeModal)
	wb, err := openLiveWorkbench(t.TempDir(), func(event core.Event) { d.postToUI(func() { d.onLiveEvent(event) }) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wb.close)
	d.live = wb
	d.historyStore = sqlstore.OpenHistory(filepath.Join(t.TempDir(), "history.json"))
	rec := assets.Record{ID: target.AssetID, Name: "menu fixture", Environment: core.EnvTesting, Driver: target.Driver,
		Host: target.Host, Port: target.Port, Database: target.Database, TLSMode: target.TLSMode, CredentialRef: "object-test"}
	if err := wb.assets.Save(rec); err != nil {
		t.Fatal(err)
	}
	if err := wb.creds.Put(rec.CredentialRef, credentials.KindUserPass, secrets); err != nil {
		t.Fatal(err)
	}
	d.reloadLiveAssets()
	d.app.module = moduleSQL
	nodes := owner.explorerState().nodes
	for _, e := range []browse.ExplorerEntry{table, view, fn, trigger} {
		nodes[e.Name] = &explorerNode{id: e.Name, asset: string(target.AssetID), entry: e, label: e.Name}
	}
	choose := func(e browse.ExplorerEntry, action string) {
		t.Helper()
		s := d.app.currentSession()
		items := d.explorerMenuItems(s, nodes[e.Name])
		d.explorerMenu = explorerMenuState{open: true, items: items, nodeID: e.Name, assetID: string(target.AssetID), session: s.id, sessionRef: s}
		for i, item := range items {
			if item.kind == action && !item.disabled {
				d.explorerMenuChoose(i)
				return
			}
			for index, child := range item.children {
				if child.kind == action && !child.disabled {
					d.explorerMenu.subItems = item.children
					d.explorerSubChoose(index)
					d.drainPending()
					return
				}
			}
		}
		t.Fatalf("%s: action %s unavailable", e.Name, action)
	}
	wait := func(label string, ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(9 * time.Second)
		for time.Now().Before(deadline) {
			d.drainPending()
			if ready() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("%s (%s)", label, d.app.toast)
	}
	completed := func(s *session) bool {
		return s != nil && s.runID == "" && s.status == statusDone && s.result != nil && s.result.raw != nil
	}
	choose(table, "gen-insert")
	wait("INSERT template should include catalog fields", func() bool {
		text := d.app.currentSession().text
		return strings.Contains(text, "menu_items") && strings.Contains(text, "payload") && strings.Contains(text, ":v1")
	})
	choose(table, "edit-data-node")
	s := d.app.currentSession()
	wait("grid edit must resolve editable table columns", func() bool {
		return completed(s) && s.gridEdit != nil && s.gridEdit.allowed[1]
	})
	s.gridEdit.changes[gridEditCell{row: 0, column: 1}] = gridEditValue{text: "11"}
	d.commitGridEditConfirmed(s, func(string) bool { return true })
	wait("grid commit and refresh", func() bool {
		return completed(s) && len(s.result.raw.Rows) == 1 && s.result.raw.Rows[0][1].Text == "11"
	})

	choose(view, "object-source")
	wait("view source did not open", func() bool { return d.app.currentSession().objectSource != nil })
	s = d.app.currentSession()
	pane := d.panes[s.id]
	if pane == nil {
		t.Fatal("view editor not mounted")
	}
	pane.SetText("CREATE VIEW source.menu_view AS SELECT id + 0 AS id FROM source.menu_items;")
	d.runCurrent()
	if !d.modal.open || d.modal.title != "应用对象定义" {
		t.Fatalf("source confirmation did not open: %s", d.app.toast)
	}
	d.modalAccept()
	wait("view edit did not reach successful terminal", func() bool { return completed(s) })

	choose(fn, "object-function-exec")
	wait("function parameters did not open", func() bool { return d.modal.open && d.modal.title == "测试函数" })
	wapi.SendMessageW(d.modal.edit, 0x000C, 0, uintptrOfUTF16("41"))
	d.modalAccept()
	s = d.app.currentSession()
	wait("function did not return 42", func() bool {
		return completed(s) && len(s.result.raw.Rows) == 1 && s.result.raw.Rows[0][0].Text == "42"
	})
	choose(fn, "routine-history")
	entries := d.historyStore.Entries()
	if s.explorer.histObjectKey == "" || len(entries) == 0 || entries[len(entries)-1].RoutineKey != s.explorer.histObjectKey {
		t.Fatalf("execution was not attributed to the selected function: %+v", entries)
	}

	choose(trigger, "object-disable")
	if !d.modal.open || d.modal.kind != modalStrong {
		t.Fatal("trigger disable must require exact-name confirmation")
	}
	wapi.SendMessageW(d.modal.edit, 0x000C, 0, uintptrOfUTF16(trigger.Name))
	d.modalAccept()
	s = d.app.currentSession()
	wait("disable trigger action", func() bool { return completed(s) })
	choose(trigger, "object-enable")
	if !d.modal.open {
		t.Fatal("enable trigger confirmation missing")
	}
	d.modalAccept()
	s = d.app.currentSession()
	wait("enable trigger action", func() bool { return completed(s) })
}
