//go:build live && windows

package postgres

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
)

const (
	v33Database  = "v33_test"
	v33AdminPW   = "v33-admin-pw"
	v33ROPW      = "v33-ro-pw"
	v33ROUser    = "v33_ro"
	v33TargetKey = "asset-v33"
)

type v33PG struct {
	major   int
	binDir  string
	rootDir string
	dataDir string
	logPath string
	port    int
	conn    *pgx.Conn
	stopped bool
}

func newV33PG(t *testing.T, major int) *v33PG {
	t.Helper()
	if os.Getenv("OPSTOOL_PG_LIVE") != "1" {
		t.Skip("OPSTOOL_PG_LIVE != 1")
	}
	envName := fmt.Sprintf("OPSTOOL_V33_PG%d", major)
	binDir := os.Getenv(envName)
	if binDir == "" {
		if major == 15 {
			binDir = `C:\Program Files\PostgreSQL\15\bin`
		} else {
			binDir = `D:\Codes\DevOpsTool\.cache\night-v30\c44-integration\pg16-binaries\bin`
		}
	}
	for _, name := range []string{"initdb.exe", "pg_ctl.exe", "postgres.exe"} {
		if _, err := os.Stat(filepath.Join(binDir, name)); err != nil {
			t.Skipf("%s missing %s: %v", envName, name, err)
		}
	}
	root, err := os.MkdirTemp("", fmt.Sprintf("opstool-v33-pg%d-", major))
	if err != nil {
		t.Fatal(err)
	}
	pg := &v33PG{
		major: major, binDir: binDir, rootDir: root,
		dataDir: filepath.Join(root, "pgdata"), logPath: filepath.Join(root, "server.log"),
		port: v33FreePort(t), stopped: true,
	}
	t.Cleanup(func() { pg.close(t) })
	pwFile := filepath.Join(root, "pwfile")
	if err := os.WriteFile(pwFile, []byte(v33AdminPW), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if out, err := v33PGCommand(ctx, filepath.Join(binDir, "initdb.exe"), "-D", pg.dataDir,
		"--username=postgres", "--auth=scram-sha-256", "--pwfile="+pwFile, "--encoding=UTF8", "--no-locale"); err != nil {
		t.Fatalf("PG%d initdb: %v\n%s", major, err, out)
	}
	conf, err := os.OpenFile(filepath.Join(pg.dataDir, "postgresql.conf"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := fmt.Fprintf(conf, "\nlisten_addresses = '127.0.0.1'\nport = %d\ntimezone = 'UTC'\nmax_connections = 50\n", pg.port)
	closeErr := conf.Close()
	if writeErr != nil {
		t.Fatal(writeErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	if err := pg.start(); err != nil {
		t.Fatalf("PG%d start: %v", major, err)
	}
	admin, err := pgx.Connect(ctx, pg.dsn("postgres", "postgres", v33AdminPW))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+v33Database); err != nil {
		_ = admin.Close(context.Background())
		t.Fatal(err)
	}
	if err := admin.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	pg.conn, err = pgx.Connect(ctx, pg.dsn(v33Database, "postgres", v33AdminPW))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pg.conn.Exec(ctx, v33PermissionSeed); err != nil {
		t.Fatalf("PG%d seed: %v", major, err)
	}
	var version string
	if err := pg.conn.QueryRow(ctx, `SHOW server_version_num`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	t.Logf("PG%d server_version_num=%s bind=127.0.0.1 port=%d", major, version, pg.port)
	return pg
}

const v33PermissionSeed = `
CREATE ROLE v33_ro LOGIN PASSWORD 'v33-ro-pw';
GRANT CONNECT ON DATABASE v33_test TO v33_ro;
CREATE SCHEMA no_usage;
CREATE TABLE no_usage.hidden(id integer);
CREATE SCHEMA select_only;
CREATE TABLE select_only.table_without_usage(id integer);
GRANT SELECT ON select_only.table_without_usage TO v33_ro;
CREATE SCHEMA mixed;
CREATE TABLE mixed.visible(id integer);
CREATE TABLE mixed.hidden(id integer);
CREATE TABLE mixed.partial(allowed integer, hidden text);
GRANT USAGE ON SCHEMA mixed TO v33_ro;
GRANT SELECT ON mixed.visible TO v33_ro;
GRANT SELECT (allowed) ON mixed.partial TO v33_ro;
CREATE SCHEMA revoke_restore;
CREATE TABLE revoke_restore.item(id integer);
GRANT USAGE ON SCHEMA revoke_restore TO v33_ro;
GRANT SELECT ON revoke_restore.item TO v33_ro;
`

func v33FreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func v33PGCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = filepath.Dir(name)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	return nil, err
}

func (pg *v33PG) start() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := v33PGCommand(ctx, filepath.Join(pg.binDir, "pg_ctl.exe"), "start", "-D", pg.dataDir,
		"-w", "-t", "20", "-l", pg.logPath)
	if err == nil {
		pg.stopped = false
	}
	return err
}

func (pg *v33PG) stop() error {
	if pg.stopped {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := v33PGCommand(ctx, filepath.Join(pg.binDir, "pg_ctl.exe"), "stop", "-D", pg.dataDir,
		"-w", "-t", "15", "-m", "fast")
	if err == nil {
		pg.stopped = true
	}
	return err
}

func (pg *v33PG) reconnect(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, pg.dsn(v33Database, "postgres", v33AdminPW))
	if err != nil {
		t.Fatal(err)
	}
	pg.conn = conn
}

func (pg *v33PG) dsn(database, user, password string) string {
	return fmt.Sprintf("postgres://%s:%s@127.0.0.1:%d/%s?sslmode=disable", user, password, pg.port, database)
}

func (pg *v33PG) target() (core.Target, core.Secrets) {
	return core.Target{
		Driver: core.DriverPostgres, AssetID: v33TargetKey, Host: "127.0.0.1", Port: pg.port,
		Database: v33Database, TLSMode: core.TLSDisable, ReadOnly: true,
	}, core.Secrets{"username": v33ROUser, "password": v33ROPW}
}

func (pg *v33PG) exec(t *testing.T, statement string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := pg.conn.Exec(ctx, statement); err != nil {
		t.Fatal(err)
	}
}

func (pg *v33PG) close(t *testing.T) {
	if pg.conn != nil {
		if err := pg.conn.Close(context.Background()); err != nil {
			t.Errorf("PG%d close fixture connection: %v", pg.major, err)
		}
	}
	if !pg.stopped {
		if err := pg.stop(); err != nil {
			t.Errorf("PG%d stop: %v", pg.major, err)
			return
		}
	}
	if err := os.RemoveAll(pg.rootDir); err != nil {
		t.Errorf("PG%d remove fixture root: %v", pg.major, err)
	}
}

func v33RelationNames(rows []core.RelationInfo) []string {
	names := make([]string, len(rows))
	for i := range rows {
		names[i] = rows[i].Name
	}
	return names
}

func v33ColumnNames(rows []core.ColumnInfo) []string {
	names := make([]string, len(rows))
	for i := range rows {
		names[i] = rows[i].Name
	}
	return names
}

func v33ReadRelations(t *testing.T, pg *v33PG, schema string) ([]core.RelationInfo, core.Paging) {
	t.Helper()
	target, secrets := pg.target()
	rows, page, err := New().Relations(context.Background(), target, secrets, v33Database, schema, core.Paging{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	return rows, page
}

func v33ReadColumns(t *testing.T, pg *v33PG, schema, relation string) ([]core.ColumnInfo, core.Paging) {
	t.Helper()
	target, secrets := pg.target()
	rows, page, err := New().Columns(context.Background(), target, secrets, v33Database, schema, relation, core.Paging{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	return rows, page
}

func TestV33C3376HealthRecoveryLive(t *testing.T) {
	pg := newV33PG(t, 16)
	t.Run("C3376", func(t *testing.T) {
		target, secrets := pg.target()
		ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
		defer cancel()
		if _, err := New().Ping(ctx, target, secrets); !core.IsKind(err, core.ErrTimeout) {
			t.Fatalf("dial deadline classification = %v", err)
		}
		healthyCtx, healthyCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer healthyCancel()
		if _, err := New().Ping(healthyCtx, target, secrets); err != nil {
			t.Fatalf("local retry after dial deadline: %v", err)
		}
	})
	t.Run("C3378", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		roleConn, err := pgx.Connect(ctx, pg.dsn(v33Database, v33ROUser, v33ROPW))
		if err != nil {
			t.Fatal(err)
		}
		var pid int
		if err := roleConn.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		if _, err := pg.conn.Exec(ctx, `SELECT pg_terminate_backend($1)`, pid); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Second)
		var terminatedErr error
		for time.Now().Before(deadline) {
			var one int
			terminatedErr = roleConn.QueryRow(ctx, `SELECT 1`).Scan(&one)
			if terminatedErr != nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if terminatedErr == nil {
			t.Fatalf("terminated backend %d still accepted queries", pid)
		}
		_ = roleConn.Close(context.Background())
		target, secrets := pg.target()
		if _, err := New().Ping(ctx, target, secrets); err != nil {
			t.Fatalf("fresh connection after termination: %v", err)
		}
	})
	t.Run("C3379", func(t *testing.T) {
		before, _ := v33ReadRelations(t, pg, "mixed")
		if err := pg.conn.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		pg.conn = nil
		if err := pg.stop(); err != nil {
			t.Fatal(err)
		}
		if err := pg.start(); err != nil {
			t.Fatal(err)
		}
		pg.reconnect(t)
		after, page := v33ReadRelations(t, pg, "mixed")
		if !reflect.DeepEqual(v33RelationNames(before), v33RelationNames(after)) || page.Total != 2 {
			t.Fatalf("catalog changed across service restart: before=%v after=%v page=%+v", v33RelationNames(before), v33RelationNames(after), page)
		}
	})
}

type v33ComparableCatalog struct {
	Relations []string
	Columns   map[string]string
}

func v33SeedComparison(t *testing.T, pg *v33PG) {
	t.Helper()
	pg.exec(t, `
		CREATE SCHEMA compare_catalog;
		GRANT USAGE ON SCHEMA compare_catalog TO v33_ro;
		CREATE TABLE compare_catalog.same_name(id bigint, amount numeric(30,10), happened_at timestamptz, label text);
		CREATE TABLE compare_catalog."CaseTable"(id integer);
		CREATE TABLE compare_catalog."casetable"(id integer);
		CREATE TABLE compare_catalog."中文表"(id integer);
		CREATE VIEW compare_catalog.same_name_view AS SELECT id, label FROM compare_catalog.same_name;
		GRANT SELECT ON compare_catalog.same_name, compare_catalog."CaseTable", compare_catalog."casetable", compare_catalog."中文表", compare_catalog.same_name_view TO v33_ro;
		CREATE SCHEMA compare_page;
		GRANT USAGE ON SCHEMA compare_page TO v33_ro;
	`)
	for i := 1; i <= 12; i++ {
		pg.exec(t, fmt.Sprintf(`CREATE TABLE %s(id integer); GRANT SELECT ON %s TO v33_ro`, QuoteQualified("compare_page", fmt.Sprintf("p%02d", i)), QuoteQualified("compare_page", fmt.Sprintf("p%02d", i))))
	}
}

func v33CaptureComparison(t *testing.T, pg *v33PG) v33ComparableCatalog {
	t.Helper()
	relations, _ := v33ReadRelations(t, pg, "compare_catalog")
	names := v33RelationNames(relations)
	sort.Strings(names)
	columns := make(map[string]string)
	for _, relation := range []string{"same_name", "same_name_view"} {
		rows, _ := v33ReadColumns(t, pg, "compare_catalog", relation)
		for _, row := range rows {
			columns[relation+"/"+row.Name] = row.TypeName
		}
	}
	return v33ComparableCatalog{Relations: names, Columns: columns}
}

func v33ServerVersion(t *testing.T, pg *v33PG) string {
	t.Helper()
	var version string
	if err := pg.conn.QueryRow(context.Background(), `SHOW server_version_num`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	return version
}

func TestV33C3386CrossVersion(t *testing.T) {
	pg15 := newV33PG(t, 15)
	pg16 := newV33PG(t, 16)
	v33SeedComparison(t, pg15)
	v33SeedComparison(t, pg16)
	snapshot15 := v33CaptureComparison(t, pg15)
	snapshot16 := v33CaptureComparison(t, pg16)
	version15 := v33ServerVersion(t, pg15)
	version16 := v33ServerVersion(t, pg16)
	t.Run("C3386", func(t *testing.T) {
		if !strings.HasPrefix(version15, "15") || !reflect.DeepEqual(snapshot15, snapshot16) {
			t.Fatalf("PG15 catalog mismatch: version=%s snapshot=%+v other=%+v", version15, snapshot15, snapshot16)
		}
	})
	t.Run("C3387", func(t *testing.T) {
		if !strings.HasPrefix(version16, "16") || !reflect.DeepEqual(snapshot16, snapshot15) {
			t.Fatalf("PG16 catalog mismatch: version=%s snapshot=%+v other=%+v", version16, snapshot16, snapshot15)
		}
	})
	t.Run("C3388", func(t *testing.T) {
		for _, pg := range []*v33PG{pg15, pg16} {
			target, _ := pg.target()
			badSecrets := core.Secrets{"username": v33ROUser, "password": "definitely-wrong"}
			if _, err := New().Ping(context.Background(), target, badSecrets); !core.IsKind(err, core.ErrAuth) {
				t.Fatalf("PG%d auth classification = %v", pg.major, err)
			}
			rows, page := v33ReadRelations(t, pg, "no_usage")
			if len(rows) != 0 || page.Total != 0 {
				t.Fatalf("PG%d permission projection leaked: %+v %+v", pg.major, rows, page)
			}
		}
	})
	t.Run("C3389", func(t *testing.T) {
		for _, pg := range []*v33PG{pg15, pg16} {
			all, allPage := v33ReadRelations(t, pg, "compare_page")
			var paged []string
			for offset := 0; offset < 12; offset += 5 {
				target, secrets := pg.target()
				rows, page, err := New().Relations(context.Background(), target, secrets, v33Database, "compare_page", core.Paging{Offset: offset, Limit: 5})
				if err != nil || page.Total != 12 {
					t.Fatalf("PG%d page offset=%d page=%+v err=%v", pg.major, offset, page, err)
				}
				paged = append(paged, v33RelationNames(rows)...)
			}
			if allPage.Total != 12 || !reflect.DeepEqual(paged, v33RelationNames(all)) || !sort.StringsAreSorted(paged) {
				t.Fatalf("PG%d paged order mismatch: paged=%v all=%v", pg.major, paged, v33RelationNames(all))
			}
		}
	})
	t.Run("C3390", func(t *testing.T) {
		for _, pg := range []*v33PG{pg15, pg16} {
			target, secrets := pg.target()
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, _, err := New().Relations(ctx, target, secrets, v33Database, "compare_catalog", core.Paging{}); !core.IsKind(err, core.ErrCanceled) {
				t.Fatalf("PG%d canceled classification = %v", pg.major, err)
			}
			rows, page := v33ReadRelations(t, pg, "compare_catalog")
			if len(rows) != 5 || page.Total != 5 {
				t.Fatalf("PG%d recovery rows=%+v page=%+v", pg.major, rows, page)
			}
		}
	})
}

func TestV33C3381FieldMapping(t *testing.T) {
	pg := newV33PG(t, 16)
	pg.exec(t, `
		CREATE SCHEMA fields;
		GRANT USAGE ON SCHEMA fields TO v33_ro;
		CREATE TABLE fields.types (
			id bigint,
			alias_source text,
			amount numeric(30,10),
			happened_at timestamptz,
			day date,
			at_time time,
			stamp timestamp,
			generated integer GENERATED ALWAYS AS (id + 1) STORED
		);
		INSERT INTO fields.types(id, alias_source, amount, happened_at, day, at_time, stamp)
			VALUES (7, 'source', 12345678901234567890.1234567890, '2024-01-01T00:00:00Z', '2024-01-01', '12:34:56.123456', '2024-01-01 12:34:56.123456');
		CREATE VIEW fields.view_types AS SELECT id, amount, happened_at, alias_source AS view_alias FROM fields.types;
		GRANT SELECT ON fields.types, fields.view_types TO v33_ro;
	`)
	t.Run("C3381", func(t *testing.T) {
		target, secrets := pg.target()
		snapshot, err := New().RunQuery(context.Background(), target, secrets, `SELECT alias_source AS query_alias FROM fields.types`, 10)
		if err != nil {
			t.Fatal(err)
		}
		columns, _ := v33ReadColumns(t, pg, "fields", "types")
		if len(snapshot.Columns) != 1 || snapshot.Columns[0].Name != "query_alias" || !v33HasColumn(columns, "alias_source") || v33HasColumn(columns, "query_alias") {
			t.Fatalf("query alias leaked into catalog: snapshot=%+v catalog=%+v", snapshot.Columns, columns)
		}
	})
	t.Run("C3382", func(t *testing.T) {
		columns, page := v33ReadColumns(t, pg, "fields", "types")
		generated := v33ColumnByName(t, columns, "generated")
		if generated.Position != 8 || generated.TypeName != "integer" || !strings.Contains(generated.Default, "id") || !strings.Contains(generated.Default, "1") || page.Total != 8 {
			t.Fatalf("generated column metadata = %+v page=%+v", generated, page)
		}
	})
	t.Run("C3383", func(t *testing.T) {
		columns, _ := v33ReadColumns(t, pg, "fields", "types")
		amount := v33ColumnByName(t, columns, "amount")
		target, secrets := pg.target()
		snapshot, err := New().RunQuery(context.Background(), target, secrets, `SELECT amount FROM fields.types`, 10)
		if err != nil {
			t.Fatal(err)
		}
		if amount.TypeName != "numeric(30,10)" || len(snapshot.Rows) != 1 || snapshot.Rows[0][0].Text != "12345678901234567890.1234567890" {
			t.Fatalf("numeric precision mismatch: column=%+v row=%+v", amount, snapshot.Rows)
		}
	})
	t.Run("C3384", func(t *testing.T) {
		columns, _ := v33ReadColumns(t, pg, "fields", "types")
		want := map[string]string{"happened_at": "timestamp with time zone", "day": "date", "at_time": "time without time zone", "stamp": "timestamp without time zone"}
		for name, typeName := range want {
			if got := v33ColumnByName(t, columns, name).TypeName; got != typeName {
				t.Fatalf("column %s type=%q want=%q", name, got, typeName)
			}
		}
	})
	t.Run("C3385", func(t *testing.T) {
		columns, page := v33ReadColumns(t, pg, "fields", "view_types")
		if !reflect.DeepEqual(v33ColumnNames(columns), []string{"id", "amount", "happened_at", "view_alias"}) || page.Total != 4 {
			t.Fatalf("view field order = %v page=%+v", v33ColumnNames(columns), page)
		}
		for i, column := range columns {
			if column.Position != i+1 || column.Schema != "fields" || column.Table != "view_types" {
				t.Fatalf("view field identity mismatch at %d: %+v", i, column)
			}
		}
	})
}

func v33HasColumn(columns []core.ColumnInfo, name string) bool {
	for _, column := range columns {
		if column.Name == name {
			return true
		}
	}
	return false
}

func v33ColumnByName(t *testing.T, columns []core.ColumnInfo, name string) core.ColumnInfo {
	t.Helper()
	for _, column := range columns {
		if column.Name == name {
			return column
		}
	}
	t.Fatalf("column %q missing from %+v", name, columns)
	return core.ColumnInfo{}
}

func TestV33C3366Permissions(t *testing.T) {
	pg := newV33PG(t, 16)
	t.Run("C3366", func(t *testing.T) {
		target, secrets := pg.target()
		schemas, page, err := New().Schemas(context.Background(), target, secrets, v33Database, core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for _, schema := range schemas {
			if schema.Name == "no_usage" {
				t.Fatalf("schema without USAGE leaked: %+v", schemas)
			}
		}
		rows, relationPage := v33ReadRelations(t, pg, "no_usage")
		columns, columnPage := v33ReadColumns(t, pg, "no_usage", "hidden")
		if len(rows) != 0 || relationPage.Total != 0 || len(columns) != 0 || columnPage.Total != 0 || page.Total < 1 {
			t.Fatalf("no-USAGE projection leaked objects: schemas=%+v relations=%+v columns=%+v", schemas, rows, columns)
		}
	})
	t.Run("C3367", func(t *testing.T) {
		target, secrets := pg.target()
		schemas, _, err := New().Schemas(context.Background(), target, secrets, v33Database, core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for _, schema := range schemas {
			if schema.Name == "select_only" {
				t.Fatalf("table SELECT without schema USAGE leaked schema: %+v", schemas)
			}
		}
		rows, page := v33ReadRelations(t, pg, "select_only")
		if len(rows) != 0 || page.Total != 0 {
			t.Fatalf("table SELECT without schema USAGE leaked relation: %+v page=%+v", rows, page)
		}
	})
	t.Run("C3368", func(t *testing.T) {
		rows, page := v33ReadRelations(t, pg, "mixed")
		names := v33RelationNames(rows)
		sort.Strings(names)
		if !reflect.DeepEqual(names, []string{"partial", "visible"}) || page.Total != 2 {
			t.Fatalf("mixed relation projection = %v page=%+v", names, page)
		}
		columns, columnPage := v33ReadColumns(t, pg, "mixed", "partial")
		if !reflect.DeepEqual(v33ColumnNames(columns), []string{"allowed"}) || columnPage.Total != 1 {
			t.Fatalf("partial column projection = %+v page=%+v", columns, columnPage)
		}
	})
	t.Run("C3369", func(t *testing.T) {
		before, beforePage := v33ReadRelations(t, pg, "revoke_restore")
		if !reflect.DeepEqual(v33RelationNames(before), []string{"item"}) || beforePage.Total != 1 {
			t.Fatalf("initial grant missing: %+v page=%+v", before, beforePage)
		}
		pg.exec(t, `REVOKE SELECT ON revoke_restore.item FROM v33_ro`)
		after, afterPage := v33ReadRelations(t, pg, "revoke_restore")
		columns, columnPage := v33ReadColumns(t, pg, "revoke_restore", "item")
		if len(after) != 0 || afterPage.Total != 0 || len(columns) != 0 || columnPage.Total != 0 {
			t.Fatalf("revoked relation remained visible: %+v %+v %+v %+v", after, afterPage, columns, columnPage)
		}
	})
	t.Run("C3370", func(t *testing.T) {
		pg.exec(t, `GRANT SELECT ON revoke_restore.item TO v33_ro`)
		rows, page := v33ReadRelations(t, pg, "revoke_restore")
		columns, columnPage := v33ReadColumns(t, pg, "revoke_restore", "item")
		if !reflect.DeepEqual(v33RelationNames(rows), []string{"item"}) || page.Total != 1 ||
			!reflect.DeepEqual(v33ColumnNames(columns), []string{"id"}) || columnPage.Total != 1 {
			t.Fatalf("restored grant not visible after reopen: %+v %+v %+v %+v", rows, page, columns, columnPage)
		}
	})
}
