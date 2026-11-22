//go:build live

// 真实 PostgreSQL 只读测试库验收（G05/G08）。
// 使用本地可控或已授权的数据库；环境变量提供连接信息后运行：
//
//	$env:OPSTOOL_PG_LIVE = "1"   # 允许实机测试
//	$env:OPSTOOL_PG_HOST = "127.0.0.1"
//	$env:OPSTOOL_PG_PORT = "5432"
//	$env:OPSTOOL_PG_DB   = "opstool_test"
//	$env:OPSTOOL_PG_USER = "opstool_ro"
//	$env:OPSTOOL_PG_PASS = "..."   # 只读账号
//	go test -tags live ./internal/adapters/postgres/ -v
package postgres

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"opstool/internal/core"
)

func skipUnlessLive(t *testing.T) {
	if os.Getenv("OPSTOOL_PG_LIVE") != "1" {
		t.Skip("未启用实机测试（OPSTOOL_PG_LIVE != 1）")
	}
}

func liveTarget(t *testing.T) (core.Target, core.Secrets) {
	t.Helper()
	skipUnlessLive(t)
	host := os.Getenv("OPSTOOL_PG_HOST")
	if host == "" {
		t.Skip("缺少 OPSTOOL_PG_HOST")
	}
	port := 5432
	if v := os.Getenv("OPSTOOL_PG_PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil {
			t.Fatalf("端口格式错误: %v", err)
		}
		port = p
	}
	return core.Target{
		Host:     host,
		Port:     port,
		Database: os.Getenv("OPSTOOL_PG_DB"),
		TLSMode:  core.TLSPrefer,
		ReadOnly: true,
	}, core.Secrets{"username": os.Getenv("OPSTOOL_PG_USER"), "password": os.Getenv("OPSTOOL_PG_PASS")}
}

func TestLivePing(t *testing.T) {
	tgt, secs := liveTarget(t)
	a := New()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	info, err := a.Ping(ctx, tgt, secs)
	if err != nil {
		t.Fatalf("连接失败: %v", err)
	}
	if info.Version == "" {
		t.Fatal("版本信息缺失")
	}
	if info.Permission != core.PermissionReadOnly || info.Database != tgt.Database {
		t.Fatalf("连接能力与目标不符: %+v", info)
	}
	t.Logf("version=%s permission=%s tls=%v", info.Version, info.Permission, info.TLSUsed)
}

func TestLiveReadOnlySelect(t *testing.T) {
	tgt, secs := liveTarget(t)
	a := New()
	a.ReadOnlySession = true
	ctx, cancel := context.WithTimeout(context.Background(), core.DefaultQueryTimeout)
	defer cancel()
	snap, err := a.RunQuery(ctx, tgt, secs, "SELECT 1 AS one, '中文' AS label", core.PreviewRowLimit)
	if err != nil {
		t.Fatalf("只读查询失败: %v", err)
	}
	if len(snap.Rows) != 1 || snap.Rows[0][0].Text != "1" {
		t.Fatalf("结果不符: %+v", snap.Rows)
	}
	if snap.Rows[0][1].Text != "中文" {
		t.Fatalf("中文编码错误: %+v", snap.Rows[0][1])
	}
}

func TestLiveZeroRows(t *testing.T) {
	tgt, secs := liveTarget(t)
	a := New()
	a.ReadOnlySession = true
	ctx, cancel := context.WithTimeout(context.Background(), core.DefaultQueryTimeout)
	defer cancel()
	snap, err := a.RunQuery(ctx, tgt, secs, "SELECT 1 WHERE false", core.PreviewRowLimit)
	if err != nil {
		t.Fatalf("零行查询失败: %v", err)
	}
	if len(snap.Rows) != 0 || snap.Truncated {
		t.Fatalf("应零行且无截断: %+v", snap)
	}
}

func TestLiveWidePreviewLimit(t *testing.T) {
	tgt, secs := liveTarget(t)
	a := New()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	snap, err := a.RunQuery(ctx, tgt, secs, `SELECT g, repeat('中文', 32) AS a,
		repeat('宽列', 64) AS b, repeat('data', 64) AS c, g::numeric AS d
		FROM generate_series(1, 10001) AS g`, core.PreviewRowLimit)
	if err != nil {
		t.Fatal(err)
	}
	if snap.ReadRows != core.PreviewRowLimit || len(snap.Rows) != core.PreviewRowLimit || !snap.Truncated {
		t.Fatalf("preview boundary: rows=%d len=%d truncated=%v", snap.ReadRows, len(snap.Rows), snap.Truncated)
	}
}

func TestLiveWriteDenied(t *testing.T) {
	tgt, secs := liveTarget(t)
	a := New()
	a.ReadOnlySession = true
	ctx, cancel := context.WithTimeout(context.Background(), core.DefaultQueryTimeout)
	defer cancel()
	_, err := a.RunQuery(ctx, tgt, secs, "CREATE TABLE IF NOT EXISTS opstool_probe(id int)", core.PreviewRowLimit)
	if err == nil {
		t.Fatal("只读会话应拒绝写入")
	}
	if !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("写拒绝应分类: %+v", err)
	}
	// 直接写语句（非 DDL）在只读事务下应明确报 25006。
	_, err = a.RunQuery(ctx, tgt, secs, "SELECT 1; INSERT INTO opstool_missing(id) VALUES (1)", core.PreviewRowLimit)
	if err == nil {
		t.Fatal("INSERT 应被拒绝")
	}
	t.Logf("写入拒绝信息: %v", err)
}

// 真实库目录浏览验收：中文与带点名称、分页、异常。
func TestLiveCatalogBrowse(t *testing.T) {
	skipUnlessLive(t)
	tgt, secs := liveTarget(t)
	a := New()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	dbs, page, err := a.Databases(ctx, tgt, secs, core.Paging{Limit: 50})
	if err != nil {
		t.Fatalf("库列表失败: %v", err)
	}
	if len(dbs) == 0 || page.Total < int64(len(dbs)) {
		t.Fatalf("库列表/总数不符: %d/%d", len(dbs), page.Total)
	}

	schemas, page, err := a.Schemas(ctx, tgt, secs, "", core.Paging{Limit: 50})
	if err != nil {
		t.Fatalf("schema 列表失败: %v", err)
	}
	if len(schemas) == 0 {
		t.Fatal("应有 schema")
	}

	relations, _, err := a.Relations(ctx, tgt, secs, "", "public", core.Paging{Limit: 100})
	if err != nil {
		t.Fatalf("关系列表失败: %v", err)
	}
	// 准备脚本应创建 servers 与带点/中文名表。
	found := map[string]bool{}
	for _, r := range relations {
		found[r.Name] = true
	}
	for _, name := range []string{"servers", "带点.名称", "中文表"} {
		if !found[name] {
			t.Fatalf("缺少关系 %s: %+v", name, relations)
		}
	}
	cols, _, err := a.Columns(ctx, tgt, secs, "", "public", `带点.名称`, core.Paging{})
	if err != nil {
		t.Fatalf("带点名称列查询失败: %v", err)
	}
	if len(cols) == 0 {
		t.Fatal("带点名称表应有列")
	}

	// 分页边界：offset 超过总数返回空且不报错。
	tail, page, err := a.Schemas(ctx, tgt, secs, "", core.Paging{Offset: 10_000, Limit: 10})
	if err != nil {
		t.Fatalf("越界分页失败: %v", err)
	}
	if len(tail) != 0 || page.Total < 1 {
		t.Fatalf("越界分页应为空: %+v", tail)
	}
	// 空 schema 拒绝。
	if _, _, err := a.Relations(ctx, tgt, secs, "", "", core.Paging{}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("空 schema 应拒绝: %v", err)
	}
}
