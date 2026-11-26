//go:build live

package postgres

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
)

const (
	v34Database = "v34_test"
	v34AdminPW  = "v34-synthetic-admin-pw"
	v34ROPW     = "v34-synthetic-ro-pw"
	v34ROUser   = "v34_ro"
)

type v34PG struct {
	major   int
	binDir  string
	rootDir string
	dataDir string
	logPath string
	port    int
	conn    *pgx.Conn
	stopped bool
}

func newV34PG(t *testing.T, major int) *v34PG {
	t.Helper()
	if os.Getenv("OPSTOOL_PG_LIVE") != "1" {
		t.Skip("OPSTOOL_PG_LIVE != 1")
	}
	binDir := os.Getenv(fmt.Sprintf("OPSTOOL_V34_PG%d", major))
	if binDir == "" {
		if major == 15 {
			binDir = `C:\Program Files\PostgreSQL\15\bin`
		} else {
			binDir = `D:\Codes\DevOpsTool\.cache\night-v30\c44-integration\pg16-binaries\bin`
		}
	}
	for _, name := range []string{"initdb.exe", "pg_ctl.exe", "postgres.exe"} {
		if _, err := os.Stat(filepath.Join(binDir, name)); err != nil {
			t.Skipf("PG%d missing %s: %v", major, name, err)
		}
	}
	root, err := os.MkdirTemp("", fmt.Sprintf("opstool-v34-pg%d-", major))
	if err != nil {
		t.Fatal(err)
	}
	pg := &v34PG{major: major, binDir: binDir, rootDir: root, dataDir: filepath.Join(root, "pgdata"), logPath: filepath.Join(root, "server.log"), port: v34FreePort(t), stopped: true}
	t.Cleanup(func() { pg.close(t) })
	pwFile := filepath.Join(root, "pwfile")
	if err := os.WriteFile(pwFile, []byte(v34AdminPW), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if out, err := v34PGCommand(ctx, filepath.Join(binDir, "initdb.exe"), "-D", pg.dataDir, "--username=postgres", "--auth=scram-sha-256", "--pwfile="+pwFile, "--encoding=UTF8", "--no-locale"); err != nil {
		t.Fatalf("PG%d initdb: %v\n%s", major, err, out)
	}
	conf, err := os.OpenFile(filepath.Join(pg.dataDir, "postgresql.conf"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := fmt.Fprintf(conf, "\nlisten_addresses = '127.0.0.1'\nport = %d\ntimezone = 'UTC'\nmax_connections = 50\n", pg.port)
	closeErr := conf.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("PG%d config: %v %v", major, writeErr, closeErr)
	}
	if err := pg.start(); err != nil {
		t.Fatalf("PG%d start: %v", major, err)
	}
	admin, err := pgx.Connect(ctx, pg.dsn("postgres", "postgres", v34AdminPW))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+v34Database); err != nil {
		_ = admin.Close(context.Background())
		t.Fatal(err)
	}
	if err := admin.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	pg.conn, err = pgx.Connect(ctx, pg.dsn(v34Database, "postgres", v34AdminPW))
	if err != nil {
		t.Fatal(err)
	}
	pg.exec(t, v34Seed)
	var version string
	if err := pg.conn.QueryRow(ctx, `SHOW server_version_num`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	t.Logf("PG%d server_version_num=%s bind=127.0.0.1 port=%d", major, version, pg.port)
	return pg
}

const v34Seed = `
CREATE ROLE v34_ro LOGIN PASSWORD 'v34-synthetic-ro-pw';
GRANT CONNECT ON DATABASE v34_test TO v34_ro;
CREATE SCHEMA catalog;
GRANT USAGE ON SCHEMA catalog TO v34_ro;
CREATE TABLE catalog.metadata (
    id bigint PRIMARY KEY,
    amount numeric(40, 12) NOT NULL DEFAULT 0,
    happened_at timestamptz,
    label text,
    doubled bigint GENERATED ALWAYS AS (id * 2) STORED
);
CREATE TABLE catalog.empty_table (id integer);
CREATE VIEW catalog.metadata_view AS SELECT id, label FROM catalog.metadata;
CREATE MATERIALIZED VIEW catalog.metadata_mv AS SELECT id, label FROM catalog.metadata;
CREATE EXTENSION postgres_fdw;
CREATE SERVER v34_fdw FOREIGN DATA WRAPPER postgres_fdw;
CREATE FOREIGN TABLE catalog.foreign_sample (id integer, label text) SERVER v34_fdw;
CREATE TABLE catalog.partitioned_sample (id integer, label text) PARTITION BY RANGE (id);
CREATE SEQUENCE catalog.unsupported_sequence;
GRANT SELECT ON catalog.metadata, catalog.empty_table, catalog.metadata_view, catalog.metadata_mv,
    catalog.foreign_sample, catalog.partitioned_sample TO v34_ro;
GRANT SELECT ON SEQUENCE catalog.unsupported_sequence TO v34_ro;
CREATE SCHEMA "odd schema";
GRANT USAGE ON SCHEMA "odd schema" TO v34_ro;
CREATE TABLE "odd schema"."odd"" table" (
    "full name" text,
    "quote""col" text,
    "select" integer,
    "中文 列" text,
    "MixedCase" text
);
INSERT INTO "odd schema"."odd"" table" VALUES ('space value', 'quote value', 7, 'unicode value', 'case value');
GRANT SELECT ON "odd schema"."odd"" table" TO v34_ro;
`

func v34FreePort(t *testing.T) int {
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

func v34PGCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = filepath.Dir(name)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return nil, cmd.Run()
}

func (pg *v34PG) start() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := v34PGCommand(ctx, filepath.Join(pg.binDir, "pg_ctl.exe"), "start", "-D", pg.dataDir, "-w", "-t", "20", "-l", pg.logPath)
	if err == nil {
		pg.stopped = false
	}
	return err
}

func (pg *v34PG) stop() error {
	if pg.stopped {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := v34PGCommand(ctx, filepath.Join(pg.binDir, "pg_ctl.exe"), "stop", "-D", pg.dataDir, "-w", "-t", "15", "-m", "fast")
	if err == nil {
		pg.stopped = true
	}
	return err
}

func (pg *v34PG) dsn(database, user, password string) string {
	return fmt.Sprintf("postgres://%s:%s@127.0.0.1:%d/%s?sslmode=disable", user, password, pg.port, database)
}

func (pg *v34PG) target() (core.Target, core.Secrets) {
	return core.Target{Driver: core.DriverPostgres, AssetID: core.AssetID(fmt.Sprintf("asset-v34-pg%d", pg.major)), Host: "127.0.0.1", Port: pg.port, Database: v34Database, TLSMode: core.TLSDisable, ReadOnly: true}, core.Secrets{"username": v34ROUser, "password": v34ROPW}
}

func (pg *v34PG) exec(t *testing.T, statement string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := pg.conn.Exec(ctx, statement); err != nil {
		t.Fatal(err)
	}
}

func (pg *v34PG) close(t *testing.T) {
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
