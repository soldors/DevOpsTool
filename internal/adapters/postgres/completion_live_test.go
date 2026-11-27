//go:build live

package postgres

import (
	"context"
	"slices"
	"testing"
	"time"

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
			functions := load(browse.CompletionRequest{List: browse.CompletionFunctions, Schema: "catalog", Prefix: "compute"})
			if len(functions) != 1 || !has(functions, "compute_metric", sqltext.CompletionFunction) {
				t.Fatalf("function scope, permission or overloaded duplicate: %+v", functions)
			}
			procedures := load(browse.CompletionRequest{List: browse.CompletionProcedures, Schema: "catalog", Prefix: "compute"})
			if len(procedures) != 1 || !has(procedures, "compute_refresh", sqltext.CompletionProcedure) {
				t.Fatalf("procedure context: %+v", procedures)
			}
		})
	}
}
