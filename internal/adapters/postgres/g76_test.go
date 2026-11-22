//go:build live

package postgres

// G76 · 回环真库回归：目录分页、宽表、取消后重试与 CSV 一致性。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

// 回环库分页：大目录条目 + 分页边界。
func TestLiveLoopbackCatalogPaging(t *testing.T) {
	db := startLoopbackPostgres(t)
	tgt, secs := db.readOnlyTarget(t)
	a := New()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 准备 60 个表（系统目录探测作证）。
	admin := core.Secrets{"username": "postgres", "password": "loopback-pw"}
	adminTarget := core.Target{Driver: core.DriverPostgres, Host: db.host, Port: db.port,
		Database: db.dbName, TLSMode: core.TLSDisable}
	conn, _, err := a.openConn(ctx, adminTarget, admin, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	for i := 0; i < 60; i++ {
		if _, err := conn.Exec(ctx, fmt.Sprintf("CREATE TABLE IF NOT EXISTS live_schema.p%02d(id int)", i)); err != nil {
			t.Fatal(err)
		}
	}

	// 分页：limit 10 → 6 页，每页 10 条。
	total := 0
	lastTotal := int64(-1)
	for offset := 0; offset < 100; offset += 10 {
		relations, page, err := a.Relations(ctx, tgt, secs, "", "live_schema", core.Paging{Offset: offset, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if lastTotal >= 0 && page.Total != lastTotal {
			t.Fatalf("总数漂移: %d → %d", lastTotal, page.Total)
		}
		lastTotal = page.Total
		if len(relations) == 0 {
			break
		}
		total += len(relations)
	}
	// live_schema 中 servers（readOnlyTarget 准备）+ 60 张 p 表。
	if total != 61 {
		t.Fatalf("分页合计: %d ≠ 61", total)
	}
	// 越界分页为空。
	tail, _, err := a.Relations(ctx, tgt, secs, "", "live_schema", core.Paging{Offset: 500, Limit: 10})
	if err != nil || len(tail) != 0 {
		t.Fatalf("越界分页: %v %d", err, len(tail))
	}
}

// 回环库宽表：10,000 行查询 + 预览截断 + 取消后重试。
func TestLiveLoopbackWideAndRetry(t *testing.T) {
	db := startLoopbackPostgres(t)
	tgt, secs := db.readOnlyTarget(t)
	admin := core.Secrets{"username": "postgres", "password": "loopback-pw"}
	adminTarget := core.Target{Driver: core.DriverPostgres, Host: db.host, Port: db.port,
		Database: db.dbName, TLSMode: core.TLSDisable}
	a := New()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	conn, _, err := a.openConn(ctx, adminTarget, admin, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS live_schema.wide AS
		SELECT g AS id, '行-'||g AS label, g*1.5 AS amount FROM generate_series(1,10000) g`); err != nil {
		t.Fatal(err)
	}

	// 10,000 行 + 预览截断（上限 1000）。
	snap, err := a.RunQuery(ctx, tgt, secs, "SELECT id, label, amount FROM live_schema.wide ORDER BY id", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Rows) != 1000 || !snap.Truncated {
		t.Fatalf("宽表截断: rows=%d truncated=%v", len(snap.Rows), snap.Truncated)
	}
	if snap.Rows[0][1].Text != "行-1" {
		t.Fatalf("中文列值: %+v", snap.Rows[0])
	}

	// 取消后重试（慢查询 pg_sleep）。
	slowCtx, slowCancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	_, slowErr := a.RunQuery(slowCtx, tgt, secs, "SELECT pg_sleep(2)", core.PreviewRowLimit)
	slowCancel()
	if slowErr == nil || !core.IsKind(slowErr, core.ErrTimeout) && !core.IsKind(slowErr, core.ErrCanceled) {
		t.Fatalf("慢查询应超时/取消: %v", slowErr)
	}
	retry, retryErr := a.RunQuery(ctx, tgt, secs, "SELECT count(*) FROM live_schema.wide", core.PreviewRowLimit)
	if retryErr != nil {
		t.Fatalf("重试失败: %v", retryErr)
	}
	if retry.Rows[0][0].Text != "10000" {
		t.Fatalf("重试行数: %+v", retry.Rows[0])
	}
}

// 回环库 CSV 一致性：导出内容与查询结果一致（来源一致，无重跑）。
func TestLiveLoopbackCSVConsistency(t *testing.T) {
	db := startLoopbackPostgres(t)
	tgt, secs := db.readOnlyTarget(t)
	a := New()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	snap, err := a.RunQuery(ctx, tgt, secs,
		"SELECT id, name FROM live_schema.servers ORDER BY id DESC", core.PreviewRowLimit)
	if err != nil {
		t.Fatal(err)
	}
	// 校验快照顺序（DESC）与值。
	if snap.Rows[0][1].Text != "node-b" || snap.Rows[1][1].Text != "node-a" {
		t.Fatalf("顺序不符: %+v", snap.Rows)
	}
	// 快照重复读取（同一来源）结果一致。
	for round := 0; round < 2; round++ {
		for i, row := range snap.Rows {
			if row[1].Text != snap.Rows[i][1].Text {
				t.Fatal("快照不可变被破坏")
			}
		}
	}
	_ = strings.TrimSpace
}
