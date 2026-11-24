//go:build live

package sqltext

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/jackc/pgx/v5"
)

func TestDay27C3PostgresDialectLoopback(t *testing.T) {
	if os.Getenv("OPSTOOL_PG_LIVE") != "1" {
		t.Skip("未启用回环真库（OPSTOOL_PG_LIVE != 1）")
	}
	port := 58432 + int(time.Now().UnixNano()%1000)
	pg := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Version(embeddedpostgres.V16).
		DataPath(filepath.Join(t.TempDir(), "pgdata")).
		Username("postgres").
		Password("loopback-pw").
		Database("opstool_test").
		Port(uint32(port)).
		RuntimePath(filepath.Join(t.TempDir(), "pgruntime")).
		Logger(os.Stderr))
	if err := pg.Start(); err != nil {
		t.Fatalf("回环 PostgreSQL 启动失败: %v", err)
	}
	t.Cleanup(func() { _ = pg.Stop() })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, fmt.Sprintf("postgres://postgres:loopback-pw@127.0.0.1:%d/opstool_test?sslmode=disable", port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())

	cases := []struct {
		name       string
		query      string
		wantValue  string
		wantColumn string
	}{
		{name: "unicode_dollar_tag", query: `SELECT $标签$半;分号$标签$ AS value`, wantValue: "半;分号", wantColumn: "value"},
		{name: "identifier_adjacent_dollar", query: `SELECT 1 AS foo$bar$`, wantValue: "1", wantColumn: "foo$bar$"},
		{name: "unicode_identifier_dollar", query: `SELECT 1 AS 表$名$`, wantValue: "1", wantColumn: "表$名$"},
		{name: "identifier_with_adjacent_dollar_signs", query: `SELECT 1 AS foo$$bar$`, wantValue: "1", wantColumn: "foo$$bar$"},
		{name: "unicode_symbol_in_dollar_tag", query: `SELECT $😀$半;分号$😀$ AS value`, wantValue: "半;分号", wantColumn: "value"},
		{name: "escape_string", query: `SELECT E'a\'b;c' AS value`, wantValue: "a'b;c", wantColumn: "value"},
		{name: "nested_comments", query: `SELECT 1 /* outer ; /* inner ; */ still ; */ AS value`, wantValue: "1", wantColumn: "value"},
	}
	var summary string
	for _, tc := range cases {
		rows, err := conn.Query(ctx, tc.query)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !rows.Next() {
			t.Fatalf("%s returned no row", tc.name)
		}
		values, err := rows.Values()
		if err != nil {
			rows.Close()
			t.Fatal(err)
		}
		fields := rows.FieldDescriptions()
		rows.Close()
		if len(values) != 1 {
			t.Fatalf("%s returned %d values", tc.name, len(values))
		}
		got := fmt.Sprint(values[0])
		if len(fields) != 1 || string(fields[0].Name) != tc.wantColumn {
			t.Fatalf("%s column = %+v, want %q", tc.name, fields, tc.wantColumn)
		}
		if got != tc.wantValue {
			t.Fatalf("%s = %q, want %q", tc.name, got, tc.wantValue)
		}
		script := tc.query + `; SELECT 2;`
		stmts := SplitAll(script)
		want := []string{tc.query, "SELECT 2"}
		if texts := c3StatementTexts(stmts); !reflect.DeepEqual(texts, want) {
			t.Fatalf("%s SplitAll = %q, want %q", tc.name, texts, want)
		}
		c3AssertByteRanges(t, script, stmts)
		summary += fmt.Sprintf("%s=ok value=%q column=%q statements=%d\n", tc.name, got, tc.wantColumn, len(stmts))
		t.Logf("%s: value=%q column=%q statements=%d", tc.name, got, tc.wantColumn, len(stmts))
	}
	if got := c3StatementTexts(SplitAll(`SELECT $1; SELECT $2;`)); !reflect.DeepEqual(got, []string{"SELECT $1", "SELECT $2"}) {
		t.Fatalf("position parameters = %q", got)
	}
	summary += "position_parameters=ok statements=2\n"
	if evidenceDir := os.Getenv("OPSTOOL_C3_EVIDENCE_DIR"); evidenceDir != "" {
		if err := os.MkdirAll(evidenceDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(evidenceDir, "c3-loopback-summary.txt"), []byte(summary), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
