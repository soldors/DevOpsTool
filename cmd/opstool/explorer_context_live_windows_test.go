package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqlident"
)

type explorerContextLiveReader interface {
	browse.ExplorerCatalogReader
	StreamQuery(context.Context, core.Target, core.Secrets, string, func([]string, []string) error) (int, error)
	StreamQueryWithHeader(context.Context, core.Target, core.Secrets, string, func([]string) error, func([]string, core.Row) error) (int, error)
}

func TestExplorerContextLivePostgres(t *testing.T) {
	if os.Getenv("OPSTOOL_EXPLORER_CONTEXT_LIVE") != "1" {
		t.Skip("set OPSTOOL_EXPLORER_CONTEXT_LIVE=1 for isolated explorer fixtures")
	}
	port, stop := startUIPostgres(t)
	defer stop()
	execSQL := func(sql string) {
		t.Helper()
		if err := uiPostgresExec(t, port, sql); err != nil {
			t.Fatal(err)
		}
	}
	execSQL("CREATE SCHEMA source; CREATE SCHEMA replay; CREATE ROLE explorer_stream_probe LOGIN; " +
		"CREATE TABLE source.first_table (id int PRIMARY KEY, label varchar(19) DEFAULT 'fixture'); " +
		"CREATE TABLE source.second_table (id int PRIMARY KEY, first_id int CONSTRAINT fk_link REFERENCES source.first_table(id)); " +
		"CREATE TABLE source.biz_visit_info (id int PRIMARY KEY); " +
		"CREATE INDEX idx_label ON source.first_table(label); " +
		"CREATE VIEW source.fixture_view AS SELECT id FROM source.first_table; " +
		"CREATE FUNCTION source.fixture(n int) RETURNS int LANGUAGE SQL AS $$SELECT n$$; " +
		"CREATE FUNCTION source.fixture(n text) RETURNS SETOF text LANGUAGE SQL AS $$SELECT n$$; " +
		"CREATE FUNCTION source.fixture_trigger_body() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NEW; END;$$; " +
		"CREATE TRIGGER fixture_trigger BEFORE INSERT ON source.first_table FOR EACH ROW EXECUTE FUNCTION source.fixture_trigger_body(); " +
		"ALTER TABLE source.first_table DISABLE TRIGGER fixture_trigger; INSERT INTO source.first_table (id) VALUES (1); " +
		"CREATE TABLE source.z_partition (id int) PARTITION BY RANGE (id); " +
		"CREATE TABLE source.m_partition PARTITION OF source.z_partition FOR VALUES FROM (0) TO (100) PARTITION BY RANGE (id); " +
		"CREATE TABLE source.a_partition PARTITION OF source.m_partition FOR VALUES FROM (0) TO (10);")
	target := core.Target{AssetID: "pg", Driver: core.DriverPostgres, Host: "127.0.0.1", Port: port, Database: "postgres", ReadOnly: true, TLSMode: core.TLSDisable}
	secrets := core.Secrets{"username": "postgres", "password": "unused"}
	script := verifyLiveExplorerContext(t, postgres.New(), target, secrets, sqlident.Postgres, 6)
	verifyPostgresExplorerStreamCleanup(t, port, target)
	// This fixture has no external schema dependencies. Repoint the generated script to an empty schema.
	replay := strings.ReplaceAll(strings.ReplaceAll(script, "\"source\".", "\"replay\"."), "source.", "replay.")
	path := filepath.Join(t.TempDir(), "replay.sql")
	if err := os.WriteFile(path, []byte(replay), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(postgresBin(), "psql.exe"), "-h", "127.0.0.1", "-p", fmt.Sprint(port),
		"-U", "postgres", "-d", "postgres", "-v", "ON_ERROR_STOP=1", "-f", path)
	cmd.Env = append(os.Environ(), "PGCLIENTENCODING=UTF8")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("PostgreSQL replay: %v: %s", err, out)
	}
	got, err := uiPostgresQuery(t, port, "SELECT count(*) FROM pg_catalog.pg_constraint WHERE conrelid='replay.second_table'::regclass AND conname='fk_link' AND confrelid='replay.first_table'::regclass")
	if err != nil || strings.TrimSpace(got) != "1" {
		t.Fatalf("PG replay foreign key: %q, %v", got, err)
	}
}

func verifyPostgresExplorerStreamCleanup(t *testing.T, port int, target core.Target) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	reader := postgres.New()
	secrets := core.Secrets{"username": "explorer_stream_probe"}
	for i := 0; i < 3; i++ {
		if _, err := streamRelationHeader(ctx, target, secrets, "pg_catalog.pg_tables"); err != nil {
			t.Fatal(err)
		}
		if count, err := reader.StreamQuery(ctx, target, secrets, "SELECT 1", func(_, _ []string) error { return nil }); err != nil || count != 1 {
			t.Fatalf("stream count=%d error=%v", count, err)
		}
	}
	if got, err := uiPostgresQuery(t, port, "SELECT count(*) FROM pg_stat_activity WHERE usename='explorer_stream_probe'"); err != nil || got != "0" {
		t.Fatalf("stream connections left after completion: %q, %v", got, err)
	}
}

func TestExplorerContextLiveLocalDB(t *testing.T) {
	if os.Getenv("OPSTOOL_EXPLORER_CONTEXT_LIVE") != "1" {
		t.Skip("set OPSTOOL_EXPLORER_CONTEXT_LIVE=1 for isolated explorer fixtures")
	}
	tool, err := exec.LookPath("sqllocaldb")
	if err != nil {
		t.Skip("sqllocaldb unavailable")
	}
	sqlcmd, err := exec.LookPath("sqlcmd")
	if err != nil {
		t.Skip("sqlcmd unavailable")
	}
	name := fmt.Sprintf("explorer_ctx_%d", time.Now().UnixNano())
	runInstance := func(args ...string) string {
		t.Helper()
		if out, err := exec.Command(tool, args...).CombinedOutput(); err != nil {
			t.Fatalf("LocalDB %v: %v: %s", args, err, out)
		} else {
			return string(out)
		}
		return ""
	}
	runInstance("create", name)
	t.Cleanup(func() {
		runInstance("stop", name)
		runInstance("delete", name)
	})
	runInstance("start", name)
	var pipe string
	for _, line := range strings.Split(runInstance("info", name), "\n") {
		if at := strings.Index(strings.ToLower(line), "pipe name:"); at >= 0 {
			pipe = strings.TrimSpace(line[at+len("pipe name:"):])
		}
	}
	if !strings.HasPrefix(pipe, "np:\\\\.\\pipe\\") {
		t.Fatal("LocalDB pipe unavailable")
	}
	execSQL := func(database, sql string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "query.sql")
		if err := os.WriteFile(path, []byte(sql), 0600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(sqlcmd, "-S", pipe, "-E", "-b", "-d", database, "-h", "-1", "-W", "-f", "65001", "-i", path).CombinedOutput()
		if err != nil {
			t.Fatalf("LocalDB query: %v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	execSQL("master", "CREATE DATABASE ["+name+"];\nGO\nCREATE LOGIN explorer_login WITH PASSWORD=N'Explorer!Fixture#26', CHECK_POLICY=OFF;\nALTER SERVER ROLE sysadmin ADD MEMBER explorer_login;")
	t.Cleanup(func() {
		execSQL("master", "ALTER DATABASE ["+name+"] SET SINGLE_USER WITH ROLLBACK IMMEDIATE; DROP DATABASE ["+name+"];")
	})
	execSQL(name, "SET QUOTED_IDENTIFIER ON;\nGO\nCREATE SCHEMA [source];\nGO\nCREATE SCHEMA [replay];\nGO\n"+
		"CREATE TABLE [source].first_table (id int IDENTITY(1,1) PRIMARY KEY, label nvarchar(19) DEFAULT N'fixture', precise numeric(38,0) NULL);\n"+
		"CREATE TABLE [source].precise_identity (id numeric(38,0) IDENTITY(9007199254740993,1) PRIMARY KEY);\n"+
		"CREATE TABLE [source].second_table (id int PRIMARY KEY, first_id int CONSTRAINT fk_link REFERENCES [source].first_table(id), CONSTRAINT chk_probe CHECK (id >= 0));\n"+
		"CREATE TABLE [source].biz_visit_info (id int PRIMARY KEY);\n"+
		"ALTER TABLE [source].second_table NOCHECK CONSTRAINT fk_link, chk_probe;\n"+
		"CREATE INDEX idx_label ON [source].first_table(label) WHERE label IS NOT NULL;\nGO\n"+
		"CREATE VIEW [source].fixture_view AS SELECT id FROM [source].first_table;\nGO\n"+
		"CREATE FUNCTION [source].fixture(@n int) RETURNS int AS BEGIN RETURN @n; END;\nGO\n"+
		"CREATE TRIGGER [source].fixture_trigger ON [source].first_table AFTER INSERT AS BEGIN SET NOCOUNT ON; END;\nGO\n"+
		"DISABLE TRIGGER [source].fixture_trigger ON [source].first_table; INSERT INTO [source].first_table (label) VALUES (N'fixture');")
	target := core.Target{AssetID: "ms", Driver: core.DriverMSSQL, Host: pipe, Port: 1433, Database: name, ReadOnly: true, TLSMode: core.TLSDisable}
	secrets := core.Secrets{"username": "explorer_login", "password": "Explorer!Fixture#26"}
	reader := mssql.New()
	defer reader.Close()
	script := verifyLiveExplorerContext(t, reader, target, secrets, sqlident.MSSQL, 4)
	// Constraint names are schema-scoped. Replace every qualification in the isolated replay.
	replay := strings.ReplaceAll(script, "[source].", "[replay].")
	execSQL(name, replay)
	got := execSQL(name, "SET NOCOUNT ON; SELECT COUNT(*) FROM sys.foreign_keys WHERE parent_object_id=OBJECT_ID(N'[replay].second_table') AND referenced_object_id=OBJECT_ID(N'[replay].first_table');")
	if got != "1" {
		t.Fatalf("LocalDB replay foreign key: %q", got)
	}
	got = execSQL(name, "SET NOCOUNT ON; SELECT CONCAT(fk.is_disabled,ck.is_disabled,':',CONVERT(varchar(40),IDENT_SEED('[replay].precise_identity'))) FROM sys.foreign_keys fk JOIN sys.check_constraints ck ON ck.parent_object_id=fk.parent_object_id WHERE fk.parent_object_id=OBJECT_ID(N'[replay].second_table');")
	if got != "11:9007199254740993" {
		t.Fatalf("SQL Server replay changed disabled constraints or exact identity seed: %q", got)
	}
}

func verifyLiveExplorerContext(t *testing.T, reader explorerContextLiveReader, target core.Target, secrets core.Secrets, dialect string, tables int) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	matches, searchPage, err := reader.Explore(ctx, target, secrets,
		browse.ExplorerRequest{Kind: browse.ExplorerSearch, Search: "biz_visit_info"}, core.Paging{Limit: 50})
	if err != nil || searchPage.Total != 1 || len(matches) != 1 || matches[0].Name != "biz_visit_info" ||
		matches[0].Database != target.Database || matches[0].Schema != "source" || matches[0].OID == 0 {
		t.Fatalf("global catalog lookup: rows=%+v page=%+v err=%v", matches, searchPage, err)
	}
	scope := browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: target.Database, Schema: "source"}
	request := browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: scope, Search: "_table", Descending: true}
	var first browse.ExplorerEntry
	for offset, name := range []string{"second_table", "first_table"} {
		entries, page, err := reader.Explore(ctx, target, secrets, request, core.Paging{Limit: 1, Offset: offset})
		if err != nil || page.Total != 2 || len(entries) != 1 || entries[0].Name != name {
			t.Fatalf("ordered and filtered page %d: %+v %+v %v", offset, entries, page, err)
		}
		first = entries[0]
	}
	links, err := reader.StreamQuery(ctx, target, secrets, foreignKeyRelationsSQL(dialect, first.OID), func(_ []string, row []string) error {
		if len(row) != 5 || row[0] != "in" || row[1] != "source" || row[2] != "second_table" || row[4] != "fk_link" {
			return fmt.Errorf("unexpected link: %v", row)
		}
		return nil
	})
	if err != nil || links != 1 {
		t.Fatalf("foreign keys: %d %v", links, err)
	}
	triggers, _, err := reader.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerTrigger, Parent: scope}, core.Paging{Limit: 10})
	if err != nil || len(triggers) != 1 || triggers[0].ParentOID != first.OID || triggers[0].ParentSchema != "source" || triggers[0].TriggerStatus != "已禁用" {
		t.Fatalf("trigger association: %+v %v", triggers, err)
	}
	routines, _, err := reader.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerFunction, Parent: scope}, core.Paging{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	calls := make(map[string]string)
	for _, routine := range routines {
		if routine.Name != "fixture" {
			continue
		}
		var kind string
		var params []routineParameter
		_, err := reader.StreamQuery(ctx, target, secrets, routineCatalogSQL(dialect, routine), func(_ []string, row []string) error {
			kind = row[0]
			if row[2] != "" {
				params = append(params, routineParameter{typ: row[2], mode: row[3]})
			}
			return nil
		})
		if err != nil || len(params) != 1 {
			t.Fatalf("routine catalog: %+v %+v %v", routine, params, err)
		}
		_, calls[kind], _ = routineTemplate(dialect, routine, kind, params)
	}
	if dialect == sqlident.Postgres {
		if !strings.HasPrefix(calls["set"], "SELECT * FROM") || !strings.Contains(calls["scalar"], "int4") {
			t.Fatalf("PostgreSQL overload templates: %v", calls)
		}
	} else if !strings.Contains(calls["FN"], "CAST(NULL AS [int])") {
		t.Fatalf("SQL Server scalar template: %v", calls)
	}
	view := browse.ExplorerEntry{Kind: browse.ExplorerView, Schema: "source", Name: "fixture_view"}
	qualified := sqlident.QuoteQualified(dialect, view.Schema, view.Name)
	readHeader := func() ([]string, error) { return streamRelationHeader(ctx, target, secrets, qualified) }
	for _, item := range []struct {
		format, query string
		count         int
	}{
		{"csv", "SELECT id FROM " + qualified + " WHERE 1=0", 0},
		{"xlsx", "SELECT id FROM " + qualified, 1},
	} {
		path := filepath.Join(t.TempDir(), "view."+item.format)
		stream := func(onRow func([]string, core.Row) error) (int, error) {
			return reader.StreamQueryWithHeader(ctx, target, secrets, item.query, nil, onRow)
		}
		exported, err := writeRelationExport(ctx, path, view, tableExportOptions{Format: item.format}, dialect, readHeader, stream)
		if err != nil || exported != item.count {
			t.Fatalf("view %s export: %d, %v", item.format, exported, err)
		}
		if item.format == "csv" {
			content, err := os.ReadFile(path)
			if err != nil || strings.TrimSpace(string(content)) != "id" {
				t.Fatalf("empty view CSV: %q, %v", content, err)
			}
		} else {
			header, rows, _, _, err := datatransfer.PreviewImport(path, view.Name, 2)
			if err != nil || len(header) != 1 || header[0] != "id" || len(rows) != 1 || rows[0][0] != "1" {
				t.Fatalf("view XLSX readback: %v, %v, %v", header, rows, err)
			}
		}
	}
	script, count, err := buildStructureExport(ctx, target, secrets, scope)
	if err != nil || count != tables || !strings.Contains(script, "idx_label") || !strings.Contains(script, "19") {
		t.Fatalf("bulk structure: count=%d err=%v SQL=%s", count, err, script)
	}
	return script
}
