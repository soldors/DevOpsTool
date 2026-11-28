package mssql

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"opstool/internal/core/browse"
)

func TestCatalogQueriesParameterizeLikeEscape(t *testing.T) {
	parent := browse.ExplorerEntry{Database: "demo", Schema: "dbo", Name: "orders", OID: 42}
	req := browse.ExplorerRequest{Parent: parent, Search: `%_[]\`}
	cases := []struct {
		name string
		run  func(context.Context, *sql.DB) error
	}{
		{name: "objects", run: func(ctx context.Context, db *sql.DB) error {
			_, _, err := (&Adapter{}).objects(ctx, db, req, "U", browse.ExplorerTable, browse.ObjectTable, 10, 0)
			return err
		}},
		{name: "functions", run: func(ctx context.Context, db *sql.DB) error {
			_, _, err := (&Adapter{}).functions(ctx, db, req, 10, 0)
			return err
		}},
		{name: "triggers", run: func(ctx context.Context, db *sql.DB) error {
			_, _, err := (&Adapter{}).triggers(ctx, db, req, 10, 0)
			return err
		}},
		{name: "sequences", run: func(ctx context.Context, db *sql.DB) error {
			_, _, err := (&Adapter{}).sequences(ctx, db, req, 10, 0)
			return err
		}},
		{name: "columns", run: func(ctx context.Context, db *sql.DB) error { _, _, err := readColumns(ctx, db, req, 10, 0); return err }},
		{name: "indexes", run: func(ctx context.Context, db *sql.DB) error {
			_, _, err := (&Adapter{}).indexes(ctx, db, req, 10, 0)
			return err
		}},
		{name: "constraints", run: func(ctx context.Context, db *sql.DB) error {
			_, _, err := (&Adapter{}).constraints(ctx, db, req, 10, 0)
			return err
		}},
		{name: "search", run: func(ctx context.Context, db *sql.DB) error {
			_, _, err := searchDatabase(ctx, db, req, "demo", 10, 0)
			return err
		}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			connector := &completionConnector{}
			db := sql.OpenDB(connector)
			defer db.Close()
			if err := tt.run(context.Background(), db); err != nil {
				t.Fatal(err)
			}
			if len(connector.queries) != 1 || !strings.Contains(connector.queries[0], "ESCAPE @escape") || strings.Contains(connector.queries[0], `ESCAPE '\'`) {
				t.Fatalf("query=%q", connector.queries)
			}
			named := make(map[string]any)
			for _, arg := range connector.args[0] {
				named[arg.Name] = arg.Value
			}
			if named["escape"] != `\` || named["pattern"] != `%\%\_\[\]\\%` {
				t.Fatalf("named arguments=%+v", named)
			}
		})
	}
}

func TestCompletionLikeEscapeArgument(t *testing.T) {
	_, args, err := completionQuery("demo", browse.CompletionRequest{List: browse.CompletionRelations, Prefix: `\`})
	if err != nil {
		t.Fatal(err)
	}
	named := make(map[string]any)
	for _, arg := range args {
		value := arg.(sql.NamedArg)
		named[value.Name] = value.Value
	}
	if named["escape"] != `\` || named["pattern"] != `%\\%` {
		t.Fatalf("named arguments=%+v", named)
	}
}
