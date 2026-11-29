//go:build live

package postgres

import (
	"context"
	"slices"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
)

func TestCompletionPostgresCatalog(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version int
	}{{"PG15", 15}, {"PG16", 16}} {
		t.Run(tc.name, func(t *testing.T) {
			pg := newV34PG(t, tc.version)
			pg.exec(t, `
				CREATE SCHEMA hidden;
				CREATE TABLE hidden.unavailable (x integer);
				GRANT SELECT ON hidden.unavailable TO v34_ro;
				CREATE TABLE public.completion_visible (id integer, hidden_col text, "客户名称" text);
				GRANT SELECT (id, "客户名称") ON public.completion_visible TO v34_ro;
				CREATE TABLE public.completion_hidden (id integer);
				CREATE TABLE catalog."completion.dot" (x integer);
				GRANT SELECT ON catalog."completion.dot" TO v34_ro;
				CREATE FUNCTION catalog.compute_metric(n integer) RETURNS integer LANGUAGE sql AS 'SELECT n';
				CREATE FUNCTION catalog.compute_metric(n text) RETURNS text LANGUAGE sql AS 'SELECT n';
				CREATE PROCEDURE catalog.compute_refresh() LANGUAGE sql AS 'SELECT 1';
				CREATE FUNCTION catalog.compute_private() RETURNS integer LANGUAGE sql AS 'SELECT 1';
				REVOKE EXECUTE ON FUNCTION catalog.compute_private() FROM PUBLIC;`)
			target, secrets := pg.target()
			db := New()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			load := func(req browse.CompletionRequest) []sqltext.CompletionItem {
				t.Helper()
				rows, err := db.Complete(ctx, target, secrets, req)
				if err != nil {
					t.Fatalf("%+v: %v", req, err)
				}
				return rows
			}
			has := func(rows []sqltext.CompletionItem, name string, kind sqltext.CompletionKind) bool {
				return slices.ContainsFunc(rows, func(item sqltext.CompletionItem) bool { return item.Name == name && item.Kind == kind })
			}
			relations := load(browse.CompletionRequest{List: browse.CompletionRelations, Prefix: "completion"})
			if !has(relations, "completion_visible", sqltext.CompletionTable) ||
				has(relations, "completion_hidden", sqltext.CompletionTable) || has(relations, "completion.dot", sqltext.CompletionTable) {
				t.Fatalf("search path/permissions: %+v", relations)
			}
			treeRelations, _, err := db.Explore(ctx, target, secrets, browse.ExplorerRequest{
				Kind: browse.ExplorerTable, Parent: browse.ExplorerEntry{Database: target.Database, Schema: "public"},
			}, core.Paging{Limit: 100})
			if err != nil {
				t.Fatal(err)
			}
			var visibleTree browse.ExplorerEntry
			for _, entry := range treeRelations {
				if entry.Name == "completion_visible" {
					visibleTree = entry
				}
			}
			var visibleItem sqltext.CompletionItem
			for _, item := range relations {
				if item.Name == "completion_visible" {
					visibleItem = item
				}
			}
			if visibleTree.OID == 0 || visibleItem.Key == "" || visibleTree.CatalogKey(target.AssetID) != visibleItem.Key {
				t.Fatalf("relation tree/completion identity: tree=%+v item=%+v", visibleTree, visibleItem)
			}
			qualified := load(browse.CompletionRequest{List: browse.CompletionRelations, Schema: "catalog", Prefix: "completion."})
			if len(qualified) != 1 || qualified[0].Name != "completion.dot" {
				t.Fatalf("qualified lookup: %+v", qualified)
			}
			hidden := load(browse.CompletionRequest{List: browse.CompletionRelations, Schema: "hidden", Prefix: "unavailable"})
			if len(hidden) != 0 {
				t.Fatalf("schema without USAGE: %+v", hidden)
			}
			cols := load(browse.CompletionRequest{List: browse.CompletionColumns, Table: "completion_visible"})
			if len(cols) != 2 || !has(cols, "客户名称", sqltext.CompletionColumn) || !has(cols, "id", sqltext.CompletionColumn) {
				t.Fatalf("column-level grants: %+v", cols)
			}
			treeColumns, _, err := db.Explore(ctx, target, secrets, browse.ExplorerRequest{
				Kind: browse.ExplorerColumn, Parent: visibleTree,
			}, core.Paging{Limit: 100})
			if err != nil || len(treeColumns) != 2 {
				t.Fatalf("column tree: %+v err=%v", treeColumns, err)
			}
			for _, item := range cols {
				found := false
				for _, entry := range treeColumns {
					if entry.Name == item.Name && entry.CatalogKey(target.AssetID) == item.Key {
						found = true
					}
				}
				if !found {
					t.Fatalf("column tree/completion identity mismatch: item=%+v tree=%+v", item, treeColumns)
				}
			}
			functions := load(browse.CompletionRequest{List: browse.CompletionFunctions, Schema: "catalog", Prefix: "compute"})
			if len(functions) != 2 || !has(functions, "compute_metric", sqltext.CompletionFunction) {
				t.Fatalf("function scope, permission or overloaded identity: %+v", functions)
			}
			if functions[0].Key == functions[1].Key || functions[0].ObjectOID == functions[1].ObjectOID || functions[0].Signature == functions[1].Signature {
				t.Fatalf("overloaded completion identities collapsed: %+v", functions)
			}
			treeFunctions, _, err := db.Explore(ctx, target, secrets, browse.ExplorerRequest{
				Kind: browse.ExplorerFunction, Parent: browse.ExplorerEntry{Database: target.Database, Schema: "catalog"},
			}, core.Paging{Limit: 100})
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range functions {
				found := false
				for _, entry := range treeFunctions {
					if entry.OID == item.ObjectOID {
						found = true
						if entry.CatalogKey(target.AssetID) != item.Key || entry.Signature != item.Signature {
							t.Fatalf("tree/completion identity mismatch: tree=%+v item=%+v", entry, item)
						}
					}
				}
				if !found {
					t.Fatalf("completion overload missing from tree: %+v", item)
				}
			}
			procedures := load(browse.CompletionRequest{List: browse.CompletionProcedures, Schema: "catalog", Prefix: "compute"})
			if len(procedures) != 1 || !has(procedures, "compute_refresh", sqltext.CompletionProcedure) {
				t.Fatalf("procedure context: %+v", procedures)
			}
		})
	}
}
