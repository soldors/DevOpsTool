//go:build live && windows

package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
)

const (
	v31AdminPassword = "v31-admin-pw"
	v31ROPW          = "v31-ro-pw"
	v31Database      = "v31_test"
)

var v31SeedStatements = []string{
	`CREATE SCHEMA v31_alpha`,
	`CREATE SCHEMA v31_beta`,
	`CREATE SCHEMA v31_empty`,
	`CREATE SCHEMA v31_private`,
	`CREATE TABLE v31_alpha.same_name(id integer)`,
	`CREATE TABLE v31_beta.same_name(id integer)`,
	`CREATE TABLE v31_alpha."CaseTable"(id integer)`,
	`CREATE TABLE v31_alpha."casetable"(id integer)`,
	`CREATE TABLE v31_alpha."中文表"(id integer)`,
	`CREATE TABLE v31_alpha."带点.表"(id integer)`,
	`CREATE TABLE v31_alpha.zero_col ()`,
	`CREATE VIEW v31_alpha.same_view AS SELECT id FROM v31_alpha.same_name`,
	`CREATE MATERIALIZED VIEW v31_alpha.same_materialized AS SELECT id FROM v31_alpha.same_name`,
	`CREATE TABLE v31_alpha.same_partitioned(id integer) PARTITION BY RANGE (id)`,
	`CREATE TABLE v31_alpha.same_partition_0 PARTITION OF v31_alpha.same_partitioned FOR VALUES FROM (0) TO (100)`,
	`CREATE TYPE v31_alpha.status_enum AS ENUM ('up', 'down')`,
	`CREATE TYPE v31_beta.status_enum AS ENUM ('ready', 'busy', 'failed')`,
	`CREATE TABLE v31_private.hidden(id integer)`,
	`CREATE TABLE v31_alpha.typical (
		id bigint NOT NULL,
		amount numeric(30,10),
		label text,
		happened_at timestamptz,
		day date,
		payload jsonb,
		token uuid,
		enabled boolean,
		raw bytea,
		gone text,
		"带""引号" text,
		"换` + "\n" + `行" text
	)`,
	`ALTER TABLE v31_alpha.typical DROP COLUMN gone`,
	`INSERT INTO v31_alpha.typical(id, amount, label, happened_at, day, payload, token, enabled, raw, "带""引号", "换` + "\n" + `行")
	 VALUES (9007199254740993, 0.10000000000000001, '中文', '2024-01-01T00:00:00Z', '2024-01-01', '{"ok":true}', '123e4567-e89b-12d3-a456-426614174000', true, decode('00ff','hex'), 'quote', 'line'), (2, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL)`,
	`CREATE ROLE v31_ro LOGIN PASSWORD '` + v31ROPW + `'`,
	`GRANT CONNECT ON DATABASE v31_test TO v31_ro`,
	`GRANT USAGE ON SCHEMA v31_alpha, v31_beta TO v31_ro`,
	`GRANT SELECT ON ALL TABLES IN SCHEMA v31_alpha, v31_beta TO v31_ro`,
	`ALTER DEFAULT PRIVILEGES IN SCHEMA v31_alpha, v31_beta GRANT SELECT ON TABLES TO v31_ro`,
	`CREATE ROLE v31_none LOGIN PASSWORD 'v31-none-pw'`,
	`GRANT CONNECT ON DATABASE v31_test TO v31_none`,
}

var v31SeedSQL = strings.Join(v31SeedStatements, "\n")

type v31PG struct {
	major      int
	binDir     string
	rootDir    string
	dataDir    string
	runtimeDir string
	logPath    string
	port       int
	stopped    bool
}

type v31CatalogFixture struct {
	pg15  *v31PG
	pg16  *v31PG
	conns map[int]*pgx.Conn
	once  sync.Once
}

func newV31CatalogFixture(t *testing.T) *v31CatalogFixture {
	t.Helper()
	if os.Getenv("OPSTOOL_PG_LIVE") != "1" {
		t.Skip("OPSTOOL_PG_LIVE != 1")
	}
	f := &v31CatalogFixture{conns: make(map[int]*pgx.Conn)}
	t.Cleanup(func() { _ = f.close() })
	f.pg15 = startV31PG(t, 15)
	f.pg16 = startV31PG(t, 16)
	for _, pg := range []*v31PG{f.pg15, f.pg16} {
		conn := pg.connect(t, "postgres", "postgres", v31AdminPassword)
		if _, err := conn.Exec(context.Background(), `CREATE DATABASE v31_test`); err != nil {
			_ = conn.Close(context.Background())
			t.Fatalf("PG%d create database: %v", pg.major, err)
		}
		_ = conn.Close(context.Background())
		conn = pg.connect(t, v31Database, "postgres", v31AdminPassword)
		f.conns[pg.major] = conn
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		for i, statement := range v31SeedStatements {
			if _, err := conn.Exec(ctx, statement); err != nil {
				cancel()
				t.Fatalf("PG%d seed statement %d: %v\n%s", pg.major, i+1, err, statement)
			}
		}
		cancel()
	}
	return f
}

func startV31PG(t *testing.T, major int) *v31PG {
	t.Helper()
	envName := fmt.Sprintf("OPSTOOL_V31_PG%d", major)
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
			t.Skipf("%s 缺少 %s: %v", envName, name, err)
		}
	}
	root, err := os.MkdirTemp("", fmt.Sprintf("opstool-v31-pg%d-", major))
	if err != nil {
		t.Fatal(err)
	}
	pg := &v31PG{
		major: major, binDir: binDir, rootDir: root,
		dataDir: filepath.Join(root, "pgdata"), runtimeDir: filepath.Join(root, "pgruntime"),
		logPath: filepath.Join(root, "server.log"), port: v31FreePort(t),
	}
	if err := os.MkdirAll(pg.runtimeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	pwFile := filepath.Join(root, "pwfile")
	if err := os.WriteFile(pwFile, []byte(v31AdminPassword), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if out, err := v31Command(ctx, filepath.Join(binDir, "initdb.exe"), "-D", pg.dataDir,
		"--username=postgres", "--auth=scram-sha-256", "--pwfile="+pwFile, "--encoding=UTF8", "--no-locale"); err != nil {
		t.Fatalf("PG%d initdb: %v\n%s", major, err, out)
	}
	config := fmt.Sprintf("\nlisten_addresses = '127.0.0.1'\nport = %d\ntimezone = 'UTC'\nmax_connections = 40\n", pg.port)
	f, err := os.OpenFile(filepath.Join(pg.dataDir, "postgresql.conf"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(config); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if out, err := v31Command(ctx, filepath.Join(binDir, "pg_ctl.exe"), "start", "-D", pg.dataDir,
		"-w", "-t", "20", "-l", pg.logPath); err != nil {
		t.Fatalf("PG%d pg_ctl start: %v\n%s", major, err, out)
	}
	return pg
}

func v31FreePort(t *testing.T) int {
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

func v31Command(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = filepath.Dir(name)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	return nil, err
}

func (pg *v31PG) dsn(database, user, password string) string {
	return fmt.Sprintf("postgres://%s:%s@127.0.0.1:%d/%s?sslmode=disable", user, password, pg.port, database)
}

func (pg *v31PG) connect(t *testing.T, database, user, password string) *pgx.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, pg.dsn(database, user, password))
	if err != nil {
		t.Fatalf("PG%d connect: %v", pg.major, err)
	}
	return conn
}

func (f *v31CatalogFixture) pg(major int) *v31PG {
	if major == 15 {
		return f.pg15
	}
	return f.pg16
}

func (f *v31CatalogFixture) conn(t *testing.T, major int) *pgx.Conn {
	t.Helper()
	conn := f.conns[major]
	if conn == nil || conn.IsClosed() {
		t.Fatalf("PG%d fixture connection closed", major)
	}
	return conn
}

func (f *v31CatalogFixture) target(major int, user, password string) (core.Target, core.Secrets) {
	pg := f.pg(major)
	return core.Target{
		Driver: core.DriverPostgres, Host: "127.0.0.1", Port: pg.port,
		Database: v31Database, TLSMode: core.TLSDisable, ReadOnly: true,
	}, core.Secrets{"username": user, "password": password}
}

func (f *v31CatalogFixture) close() error {
	var first error
	f.once.Do(func() {
		for _, conn := range f.conns {
			if err := conn.Close(context.Background()); err != nil && first == nil {
				first = err
			}
		}
		for _, pg := range []*v31PG{f.pg15, f.pg16} {
			if pg == nil || pg.stopped {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			out, err := v31Command(ctx, filepath.Join(pg.binDir, "pg_ctl.exe"), "stop", "-D", pg.dataDir,
				"-w", "-t", "15", "-m", "fast")
			cancel()
			if err != nil && first == nil {
				first = fmt.Errorf("PG%d stop: %v: %s", pg.major, err, out)
				continue
			}
			pg.stopped = true
			if err := os.RemoveAll(pg.rootDir); err != nil && first == nil {
				first = err
			}
		}
	})
	return first
}

func TestV31C31Catalog(t *testing.T) {
	f := newV31CatalogFixture(t)
	t.Run("C3101", func(t *testing.T) { testV31C3101(t, f) })
	t.Run("C3102", func(t *testing.T) { testV31C3102(t, f) })
	t.Run("C3103", func(t *testing.T) { testV31C3103(t, f) })
	t.Run("C3104", func(t *testing.T) { testV31C3104(t, f) })
	t.Run("C3105", func(t *testing.T) { testV31C3105(t, f) })
	t.Run("C3106", func(t *testing.T) { testV31C3106(t, f) })
	t.Run("C3107", func(t *testing.T) { testV31C3107(t, f) })
	t.Run("C3108", func(t *testing.T) { testV31C3108(t, f) })
	t.Run("C3109", func(t *testing.T) { testV31C3109(t, f) })
	t.Run("C3110", func(t *testing.T) { testV31C3110(t, f) })
}

func testV31C3101(t *testing.T, f *v31CatalogFixture) {
	a := New()
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		dbs, page, err := a.Databases(context.Background(), target, secrets, core.Paging{Limit: 5})
		if err != nil || page.Total < 1 || len(dbs) == 0 {
			t.Fatalf("PG%d Databases: len=%d page=%+v err=%v", major, len(dbs), page, err)
		}
		schemas, page, err := a.Schemas(context.Background(), target, secrets, v31Database, core.Paging{Limit: 5})
		if err != nil || page.Total < 1 || len(schemas) == 0 {
			t.Fatalf("PG%d Schemas: len=%d page=%+v err=%v", major, len(schemas), page, err)
		}
		relations, page, err := a.Relations(context.Background(), target, secrets, v31Database, "v31_alpha", core.Paging{Limit: 5})
		if err != nil || page.Total < 1 || len(relations) == 0 {
			t.Fatalf("PG%d Relations: len=%d page=%+v err=%v", major, len(relations), page, err)
		}
		columns, page, err := a.Columns(context.Background(), target, secrets, v31Database, "v31_alpha", "typical", core.Paging{Limit: 5})
		if err != nil || page.Total < 1 || len(columns) == 0 {
			t.Fatalf("PG%d Columns: len=%d page=%+v err=%v", major, len(columns), page, err)
		}
		t.Logf("PG%d catalog entries=Databases,Schemas,Relations,Columns paging=Offset,Limit,Total", major)
	}
}

func testV31C3102(t *testing.T, f *v31CatalogFixture) {
	pg := f.pg15
	var versionNum, listen string
	if err := f.conn(t, 15).QueryRow(context.Background(), `SELECT current_setting('server_version_num'), current_setting('listen_addresses')`).Scan(&versionNum, &listen); err != nil {
		t.Fatal(err)
	}
	if versionNum != "150003" || listen != "127.0.0.1" {
		t.Fatalf("PG15 version=%q listen=%q", versionNum, listen)
	}
	t.Logf("PG15 server_version_num=%s bind=%s port=%d data=%s", versionNum, listen, pg.port, pg.dataDir)
}

func testV31C3103(t *testing.T, f *v31CatalogFixture) {
	pg := f.pg16
	var versionNum, listen, tempDir string
	if err := f.conn(t, 16).QueryRow(context.Background(), `SELECT current_setting('server_version_num'), current_setting('listen_addresses'), current_setting('data_directory')`).Scan(&versionNum, &listen, &tempDir); err != nil {
		t.Fatal(err)
	}
	if versionNum != "160003" || listen != "127.0.0.1" || !strings.EqualFold(filepath.Clean(tempDir), filepath.Clean(pg.dataDir)) {
		t.Fatalf("PG16 version=%q listen=%q data=%q want=%q", versionNum, listen, tempDir, pg.dataDir)
	}
	t.Logf("PG16 server_version_num=%s bind=%s port=%d data=%s runtime=%s", versionNum, listen, pg.port, pg.dataDir, pg.runtimeDir)
}

func testV31C3104(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		conn := f.conn(t, major)
		var alphaOID, betaOID uint32
		if err := conn.QueryRow(context.Background(), `SELECT 'v31_alpha.same_name'::regclass::oid, 'v31_beta.same_name'::regclass::oid`).Scan(&alphaOID, &betaOID); err != nil {
			t.Fatal(err)
		}
		if alphaOID == 0 || betaOID == 0 || alphaOID == betaOID {
			t.Fatalf("PG%d same-name OIDs alpha=%d beta=%d", major, alphaOID, betaOID)
		}
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		rows, _, err := New().Relations(context.Background(), target, secrets, v31Database, "v31_alpha", core.Paging{})
		if err != nil || !v31HasRelation(rows, "same_name") {
			t.Fatalf("PG%d alpha relation missing: %+v %v", major, rows, err)
		}
		t.Logf("PG%d same_name alpha_oid=%d beta_oid=%d distinct=true", major, alphaOID, betaOID)
	}
}

func testV31C3105(t *testing.T, f *v31CatalogFixture) {
	want := []string{"CaseTable", "casetable", "same_materialized", "same_name", "same_partition_0", "same_partitioned", "same_view", "typical", "zero_col", "中文表", "带点.表"}
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		rows, _, err := New().Relations(context.Background(), target, secrets, v31Database, "v31_alpha", core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, len(rows))
		for i := range rows {
			got[i] = rows[i].Name
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("PG%d relation names=%q want=%q", major, got, want)
		}
		t.Logf("PG%d exact_names=%q", major, got)
	}
}

func testV31C3106(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		rows, page, err := New().Relations(context.Background(), target, secrets, v31Database, "v31_empty", core.Paging{Limit: 7, Offset: 0})
		if err != nil || len(rows) != 0 || page.Total != 0 || page.Offset != 0 || page.Limit != 7 {
			t.Fatalf("PG%d empty page rows=%+v page=%+v err=%v", major, rows, page, err)
		}
		next := page.Offset + len(rows)
		if next < int(page.Total) {
			t.Fatalf("PG%d false next page", major)
		}
		t.Logf("PG%d empty_schema rows=0 total=0 has_next=false", major)
	}
}

func testV31C3107(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		rows, _, err := New().Relations(context.Background(), target, secrets, v31Database, "v31_alpha", core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]core.RelationKind{
			"same_name": core.RelationTable, "same_partitioned": core.RelationTable,
			"same_partition_0": core.RelationTable, "same_view": core.RelationView,
			"same_materialized": core.RelationView,
		} {
			row, ok := v31Relation(rows, name)
			if !ok || row.Kind != want {
				t.Fatalf("PG%d relation %q = %+v want %s", major, name, row, want)
			}
		}
		t.Logf("PG%d partitioned=table view=view materialized=view", major)
	}
}

func testV31C3108(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		rows, page, err := New().Columns(context.Background(), target, secrets, v31Database, "v31_alpha", "zero_col", core.Paging{Limit: 10})
		if err != nil || len(rows) != 0 || page.Total != 0 {
			t.Fatalf("PG%d zero columns rows=%+v page=%+v err=%v", major, rows, page, err)
		}
		var visible int
		if err := f.conn(t, major).QueryRow(context.Background(), `SELECT count(*) FROM pg_attribute WHERE attrelid='v31_alpha.zero_col'::regclass AND attnum>0 AND NOT attisdropped`).Scan(&visible); err != nil {
			t.Fatal(err)
		}
		if visible != 0 {
			t.Fatalf("PG%d visible columns=%d", major, visible)
		}
		t.Logf("PG%d zero_column_object visible_columns=0", major)
	}
}

type v31CatalogSample struct {
	Databases []core.DatabaseInfo
	Schemas   []core.SchemaInfo
	Relations []core.RelationInfo
	Columns   []core.ColumnInfo
}

func v31Sample(t *testing.T, f *v31CatalogFixture, major int) v31CatalogSample {
	t.Helper()
	a := New()
	target, secrets := f.target(major, "v31_ro", v31ROPW)
	dbs, _, err := a.Databases(context.Background(), target, secrets, core.Paging{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var sample v31CatalogSample
	for _, db := range dbs {
		if db.Name == v31Database {
			sample.Databases = append(sample.Databases, db)
		}
	}
	schemas, _, err := a.Schemas(context.Background(), target, secrets, v31Database, core.Paging{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, schema := range schemas {
		if strings.HasPrefix(schema.Name, "v31_") {
			sample.Schemas = append(sample.Schemas, schema)
		}
	}
	for _, schema := range []string{"v31_alpha", "v31_beta"} {
		rows, _, err := a.Relations(context.Background(), target, secrets, v31Database, schema, core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		sample.Relations = append(sample.Relations, rows...)
	}
	cols, _, err := a.Columns(context.Background(), target, secrets, v31Database, "v31_alpha", "typical", core.Paging{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	sample.Columns = cols
	return sample
}

func testV31C3109(t *testing.T, f *v31CatalogFixture) {
	pg15 := v31Sample(t, f, 15)
	pg16 := v31Sample(t, f, 16)
	if !reflect.DeepEqual(pg15, pg16) {
		t.Fatalf("normalized catalog mismatch\nPG15=%+v\nPG16=%+v", pg15, pg16)
	}
	t.Logf("catalog_equal=true databases=%d schemas=%d relations=%d columns=%d", len(pg15.Databases), len(pg15.Schemas), len(pg15.Relations), len(pg15.Columns))
}

func testV31C3110(t *testing.T, f *v31CatalogFixture) {
	sum := sha256.Sum256([]byte(v31SeedSQL))
	digest := hex.EncodeToString(sum[:])
	pg15Root, pg16Root := f.pg15.rootDir, f.pg16.rootDir
	if err := f.close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{pg15Root, pg16Root} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("temporary path still exists: %s err=%v", path, err)
		}
	}
	t.Logf("seed_sha256=%s pg15_cleanup=removed pg16_cleanup=removed", digest)
}

func v31HasRelation(rows []core.RelationInfo, name string) bool {
	_, ok := v31Relation(rows, name)
	return ok
}

func v31Relation(rows []core.RelationInfo, name string) (core.RelationInfo, bool) {
	for _, row := range rows {
		if row.Name == name {
			return row, true
		}
	}
	return core.RelationInfo{}, false
}
