//go:build live

// G75 · 回环真实 PostgreSQL 验收（embedded-postgres 本地下载二进制）。
// 环境变量门控：OPSTOOL_PG_LIVE=1 启用；数据目录/端口由测试分配。
// 依赖说明：github.com/fergusstrange/embedded-postgres 为测试专用依赖
// （下载 zonky 原生二进制到用户缓存），生产代码不引用；交 Codex 核对。

package postgres

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"

	"opstool/internal/core"
)

type loopbackDB struct {
	pg     *embeddedpostgres.EmbeddedPostgres
	host   string
	port   int
	dbName string
}

// startLoopbackPostgres 启动独立回环 PostgreSQL（临时数据目录，固定端口段）。
func startLoopbackPostgres(t *testing.T) *loopbackDB {
	t.Helper()
	if os.Getenv("OPSTOOL_PG_LIVE") != "1" {
		t.Skip("未启用回环真库（OPSTOOL_PG_LIVE != 1）")
	}
	dataDir := filepath.Join(t.TempDir(), "pgdata")
	port := 55432 + int(time.Now().UnixNano()%1000)
	pg := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Version(embeddedpostgres.V16).
		DataPath(dataDir).
		Username("postgres").
		Password("loopback-pw").
		Database("opstool_test").
		Port(uint32(port)).
		RuntimePath(filepath.Join(t.TempDir(), "pgruntime")).
		Logger(os.Stderr))
	if err := pg.Start(); err != nil {
		t.Skipf("回环 PostgreSQL 启动失败（二进制下载或端口问题）: %v", err)
	}
	t.Cleanup(func() { _ = pg.Stop() })
	return &loopbackDB{pg: pg, host: "127.0.0.1", port: port, dbName: "opstool_test"}
}

// readOnlyTarget 准备只读角色 opstool_ro 与最小数据集（系统目录探测作证）。
func (db *loopbackDB) readOnlyTarget(t *testing.T) (core.Target, core.Secrets) {
	t.Helper()
	admin := core.Secrets{"username": "postgres", "password": "loopback-pw"}
	adminTarget := core.Target{
		Driver: core.DriverPostgres, Host: db.host, Port: db.port,
		Database: db.dbName, TLSMode: core.TLSDisable, ReadOnly: false,
	}
	a := New()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, _, err := a.openConn(ctx, adminTarget, admin, 0)
	if err != nil {
		t.Fatalf("管理员连接失败: %v", err)
	}
	defer conn.Close(context.Background())

	_, err = conn.Exec(ctx, `
		DROP ROLE IF EXISTS opstool_ro;
		CREATE ROLE opstool_ro LOGIN PASSWORD 'ro-pw-74';
		GRANT CONNECT ON DATABASE `+db.dbName+` TO opstool_ro;
		CREATE SCHEMA IF NOT EXISTS live_schema;
		CREATE TABLE live_schema.servers(id int PRIMARY KEY, name text, status text);
		INSERT INTO live_schema.servers VALUES (1,'node-a','healthy'),(2,'node-b','down');
		GRANT USAGE ON SCHEMA live_schema TO opstool_ro;
		GRANT SELECT ON ALL TABLES IN SCHEMA live_schema TO opstool_ro;
		ALTER DEFAULT PRIVILEGES IN SCHEMA live_schema GRANT SELECT ON TABLES TO opstool_ro;`)
	if err != nil {
		t.Fatalf("只读角色准备失败: %v", err)
	}
	return core.Target{
		Driver: core.DriverPostgres, Host: db.host, Port: db.port,
		Database: db.dbName, TLSMode: core.TLSDisable, ReadOnly: true,
	}, core.Secrets{"username": "opstool_ro", "password": "ro-pw-74"}
}

func TestLiveLoopbackDefaultDatabase(t *testing.T) {
	db := startLoopbackPostgres(t)
	target, secrets := db.readOnlyTarget(t)
	target.Database = ""
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	adapter := New()
	adapter.ReadOnlySession = true
	info, err := adapter.Ping(ctx, target, secrets)
	if err != nil || info.Database != "postgres" || info.Permission != core.PermissionReadOnly {
		t.Fatalf("blank database did not open a read-only session on postgres: %+v, %v", info, err)
	}
}

func TestLiveLoopbackPing(t *testing.T) {
	db := startLoopbackPostgres(t)
	tgt, secs := db.readOnlyTarget(t)
	a := New()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	info, err := a.Ping(ctx, tgt, secs)
	if err != nil {
		t.Fatalf("只读角色 Ping 失败: %v", err)
	}
	if info.Version == "" {
		t.Fatal("版本信息缺失")
	}
	if info.Permission != core.PermissionReadOnly {
		t.Fatalf("只读角色应报告 read-only: %s", info.Permission)
	}
	t.Logf("loopback PG: %s permission=%s tls=%v", info.Version, info.Permission, info.TLSUsed)
}

func TestLiveLoopbackReadOnlySelect(t *testing.T) {
	db := startLoopbackPostgres(t)
	tgt, secs := db.readOnlyTarget(t)
	a := New()
	a.ReadOnlySession = true
	ctx, cancel := context.WithTimeout(context.Background(), core.DefaultQueryTimeout)
	defer cancel()
	snap, err := a.RunQuery(ctx, tgt, secs, "SELECT id, name FROM live_schema.servers ORDER BY id", core.PreviewRowLimit)
	if err != nil {
		t.Fatalf("只读查询失败: %v", err)
	}
	if len(snap.Rows) != 2 || snap.Rows[0][1].Text != "node-a" {
		t.Fatalf("结果不符: %+v", snap.Rows)
	}
	// 零行。
	snap2, err := a.RunQuery(ctx, tgt, secs, "SELECT 1 WHERE false", core.PreviewRowLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap2.Rows) != 0 || snap2.Truncated {
		t.Fatalf("零行语义: %+v", snap2)
	}
}

func TestLiveLoopbackWriteDenied(t *testing.T) {
	db := startLoopbackPostgres(t)
	tgt, secs := db.readOnlyTarget(t)
	a := New()
	a.ReadOnlySession = true
	ctx, cancel := context.WithTimeout(context.Background(), core.DefaultQueryTimeout)
	defer cancel()

	// DDL 拒绝（无权限）。
	_, ddlErr := a.RunQuery(ctx, tgt, secs, "CREATE TABLE live_schema.probe(id int)", core.PreviewRowLimit)
	if ddlErr == nil {
		t.Fatal("DDL 应被拒绝")
	} else if !core.IsKind(ddlErr, core.ErrPermission) && !core.IsKind(ddlErr, core.ErrInternal) {
		t.Fatalf("写拒绝分类: %+v", ddlErr)
	}
	// INSERT 拒绝（只读会话 25006）。
	_, insertErr := a.RunQuery(ctx, tgt, secs, "INSERT INTO live_schema.servers VALUES (9,'x','y')", core.PreviewRowLimit)
	if insertErr == nil {
		t.Fatal("INSERT 应被拒绝")
	}
	t.Logf("写拒绝: %v", insertErr)
	// 业务数据未被改动。
	snap, err := a.RunQuery(ctx, tgt, secs, "SELECT count(*) FROM live_schema.servers", core.PreviewRowLimit)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Rows[0][0].Text != "2" {
		t.Fatalf("业务数据被改动: %+v", snap.Rows)
	}
}

func TestLiveLoopbackMetadata(t *testing.T) {
	db := startLoopbackPostgres(t)
	tgt, secs := db.readOnlyTarget(t)
	a := New()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	_, page, err := a.Databases(ctx, tgt, secs, core.Paging{Limit: 50})
	if err != nil || page.Total < 1 {
		t.Fatalf("库列表失败: %v page=%+v", err, page)
	}
	schemas, _, err := a.Schemas(ctx, tgt, secs, "", core.Paging{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sc := range schemas {
		if sc.Name == "live_schema" {
			found = true
		}
	}
	if !found {
		t.Fatalf("live_schema 缺失: %+v", schemas)
	}
	relations, _, err := a.Relations(ctx, tgt, secs, "", "live_schema", core.Paging{})
	if err != nil {
		t.Fatal(err)
	}
	if len(relations) == 0 {
		t.Fatal("应有关系")
	}
}

func TestLiveLoopbackCatalogColumnGrants(t *testing.T) {
	db := startLoopbackPostgres(t)
	target, secrets := db.readOnlyTarget(t)
	adapter := New()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	adminTarget := target
	adminTarget.ReadOnly = false
	conn, _, err := adapter.openConn(ctx, adminTarget, core.Secrets{
		"username": "postgres",
		"password": "loopback-pw",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	_, err = conn.Exec(ctx, `
		CREATE SCHEMA restricted_catalog;
		GRANT USAGE ON SCHEMA restricted_catalog TO opstool_ro;
		CREATE TABLE restricted_catalog.partially_visible (allowed int, hidden text);
		CREATE TABLE restricted_catalog.fully_hidden (hidden int);
		GRANT SELECT (allowed) ON restricted_catalog.partially_visible TO opstool_ro;
	`)
	if err != nil {
		t.Fatal(err)
	}

	relations, page, err := adapter.Relations(ctx, target, secrets, db.dbName, "restricted_catalog", core.Paging{Offset: -1})
	if err != nil || page.Total != 1 || page.Limit != defaultCatalogPage || page.Offset != 0 ||
		len(relations) != 1 || relations[0].Name != "partially_visible" {
		t.Fatalf("column grant must expose only its relation: rows=%+v page=%+v err=%v", relations, page, err)
	}
	columns, page, err := adapter.Columns(ctx, target, secrets, db.dbName, "restricted_catalog", "partially_visible", core.Paging{})
	if err != nil || page.Total != 1 || len(columns) != 1 || columns[0].Name != "allowed" {
		t.Fatalf("column grant must expose only the granted column: rows=%+v page=%+v err=%v", columns, page, err)
	}
	columns, page, err = adapter.Columns(ctx, target, secrets, db.dbName, "live_schema", "servers", core.Paging{})
	if err != nil || page.Total != 3 || len(columns) != 3 {
		t.Fatalf("table grant must expose all columns: rows=%+v page=%+v err=%v", columns, page, err)
	}
}
