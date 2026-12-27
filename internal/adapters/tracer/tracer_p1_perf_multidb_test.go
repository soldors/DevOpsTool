package tracer

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestContainsFoldASCIIAndMatchKeyword(t *testing.T) {
	if !containsFoldASCII("SELECT * FROM Orders", "from orders") || containsFoldASCII("hello", "xyz") {
		t.Fatal("ASCII fold basic")
	}
	if allocs := testing.AllocsPerRun(200, func() { _ = containsFoldASCII("SELECT * FROM Orders WHERE id=1", "orders") }); allocs != 0 {
		t.Fatalf("ASCII fold allocated: %v", allocs)
	}
	if !containsFoldASCII("中文 ABC 数据库", "abc") || !containsFoldASCII("中文ABC", "中文abc") || containsFoldASCII("中文ABC", "xyz") {
		t.Fatal("mixed unicode fold")
	}
	ev := TraceEvent{SQL: "select * from Orders where Name='Alice'", Database: "订单库", AppName: "WardApp.exe", SPID: 57}
	if !matchKeyword(ev, "ORDERS") || !matchKeyword(ev, "alice") || !matchKeyword(ev, "订单") || !matchKeyword(ev, "57") || matchKeyword(ev, "不存在") {
		t.Fatal("matchKeyword fold behavior")
	}
}

func TestRingAppendSinceIncrementalAndWrapReset(t *testing.T) {
	r := NewRing(4)
	ev := func(id string) TraceEvent { return TraceEvent{ID: id} }
	r.Append(ev("1"), ev("2"))
	if _, _, reset := r.AppendSince(2, nil); reset {
		t.Fatal("fresh seen should not reset")
	}
	r.Append(ev("3"), ev("4"))
	out, total, reset := r.AppendSince(2, nil)
	if reset || total != 4 || len(out) != 2 || out[0].ID != "3" || out[1].ID != "4" {
		t.Fatalf("incremental tail: %+v %d %v", out, total, reset)
	}
	if out, _, reset := r.AppendSince(4, nil); reset || len(out) != 0 {
		t.Fatalf("empty incremental: %v %v", out, reset)
	}
	r.Append(ev("5"), ev("6"))
	if _, _, reset := r.AppendSince(1, nil); !reset {
		t.Fatal("overflow delta should reset")
	}
	r.Clear()
	if _, _, reset := r.AppendSince(4, nil); !reset {
		t.Fatal("clear should reset")
	}
	if _, _, reset := r.AppendSince(0, nil); !reset {
		t.Fatal("seenTotal=0 must use full rebuild")
	}
}

func TestParseAndFormatMSSQLSpExecutesql(t *testing.T) {
	sql := "EXEC sys.sp_executesql N'SELECT * FROM Orders WHERE id=@p1 AND note=@p10', N'@p1 int, @p10 nvarchar(50)', @p1 = 42, @p10 = N'O''Brien'"
	body, ps, ok := ParseMSSQLSpExecutesql(sql)
	if !ok || body != "SELECT * FROM Orders WHERE id=@p1 AND note=@p10" || len(ps) != 2 {
		t.Fatalf("parse named: ok=%v body=%q params=%+v", ok, body, ps)
	}
	if ps[0].Name != "@p1" || ps[0].Type != "int" || ps[0].Value != "42" || ps[1].Value != "O'Brien" {
		t.Fatalf("named params=%+v", ps)
	}
	got := FormatMSSQLWithParams(body, ps)
	if got != "SELECT * FROM Orders WHERE id=42 AND note='O''Brien'" {
		t.Fatalf("format named=%q", got)
	}
	body, ps, ok = ParseMSSQLSpExecutesql("EXEC sp_executesql N'SELECT @a, @b, @c', N'@a int, @b nvarchar(10), @c int', 5, N'hi', NULL")
	if !ok || len(ps) != 3 || ps[0].Value != "5" || ps[1].Value != "hi" || ps[2].Value != "NULL" {
		t.Fatalf("positional parse: ok=%v %+v", ok, ps)
	}
	// @p1 must not match prefix inside @p10.
	if got := FormatMSSQLWithParams("SELECT @p1, @p10, '@p1' -- @p1", []Param{{Name: "@p1", Type: "int", Value: "7"}}); got != "SELECT 7, @p10, '@p1' -- @p1" {
		t.Fatalf("prefix/lexical guard: %q", got)
	}
	// Escaped quote in body.
	if b, _, ok := ParseMSSQLSpExecutesql("EXEC sp_executesql N'SELECT ''x'''"); !ok || b != "SELECT 'x'" {
		t.Fatalf("escaped quote body=%q ok=%v", b, ok)
	}
	for _, bad := range []string{
		"EXEC sp_other N'SELECT 1'",
		"SELECT 1",
		"EXEC sp_executesql N'SELECT @p1', N'@p1 int', @p1 = 1+2",
		"EXEC sp_executesql N'SELECT @p1', N'@p1 int', @p1 = GETDATE()",
	} {
		if _, _, ok := ParseMSSQLSpExecutesql(bad); ok {
			t.Fatalf("unsafe expression accepted: %s", bad)
		}
	}
}

type p1FakeQueryRunner struct {
	queries []string
	cols    []string
	rows    [][]string
	err     error
}

func (f *p1FakeQueryRunner) StreamQuery(_ context.Context, _ core.Target, _ core.Secrets, sql string, fn func(cols []string, row []string) error) (int, error) {
	f.queries = append(f.queries, sql)
	if f.err != nil {
		return 0, f.err
	}
	for _, r := range f.rows {
		if err := fn(f.cols, r); err != nil {
			return 0, err
		}
	}
	return len(f.rows), nil
}

func TestMySQLAndPostgresReadOnlyEnginePollAndDedup(t *testing.T) {
	mcols := []string{"ID", "USER", "HOST", "DB", "COMMAND", "TIME", "STATE", "INFO"}
	mrows := [][]string{
		{"101", "app", "10.0.0.5:1234", "orders", "Query", "1.5", "executing", "SELECT * FROM orders WHERE id=1"},
		{"101", "app", "10.0.0.5:1234", "orders", "Query", "1.5", "executing", "SELECT * FROM orders WHERE id=1"},
		{"102", "app", "10.0.0.6:1234", "orders", "Query", "0.25", "Sending data", "SELECT 2"},
	}
	mr := &p1FakeQueryRunner{cols: mcols, rows: mrows}
	me := NewMySQLEngine(mr, core.Target{}, core.Secrets{}, MySQLConfig{Interval: time.Second})
	if err := me.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	evs, err := me.Poll(context.Background())
	if err != nil || len(evs) != 2 {
		t.Fatalf("mysql poll len=%d err=%v", len(evs), err)
	}
	if evs[0].Engine != EngineMySQL || evs[0].SPID != 101 || evs[0].DurationMS != 1500 || evs[0].Database != "orders" || evs[0].ClientHost != "10.0.0.5:1234" || evs[0].Login != "app" || evs[0].WaitType != "executing" {
		t.Fatalf("mysql event mapping=%+v", evs[0])
	}
	if !strings.Contains(mr.queries[0], "information_schema.PROCESSLIST") || !strings.Contains(mr.queries[0], "ID <> CONNECTION_ID()") || !strings.Contains(mr.queries[0], "COMMAND <> 'Sleep'") {
		t.Fatalf("mysql query not read-only self-excluding: %s", mr.queries[0])
	}
	if ev2, _ := me.Poll(context.Background()); len(ev2) != 0 {
		t.Fatal("mysql duplicate not deduped")
	}
	mr.rows = nil
	if _, err := me.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	mr.rows = mrows
	again, err := me.Poll(context.Background())
	if err != nil || len(again) == 0 || again[0].ID == "" || again[0].ID == evs[0].ID {
		t.Fatal("new execution after idle must receive a fresh event ID", err)
	}
	permissionRunner := &p1FakeQueryRunner{err: errors.New("Error 1227: Access denied; you need the PROCESS privilege for this operation")}
	me2 := NewMySQLEngine(permissionRunner, core.Target{}, core.Secrets{}, MySQLConfig{})
	_ = me2.Start(context.Background())
	if _, err := me2.Poll(context.Background()); err == nil || !strings.Contains(err.Error(), "PROCESS") || !strings.Contains(err.Error(), "权限") {
		t.Fatalf("mysql permission hint: %v", err)
	}

	pcols := []string{"pid", "usename", "host", "datname", "application_name", "state", "wait_event_type", "wait_event", "duration_ms", "blockers", "query"}
	prows := [][]string{
		{"4242", "appuser", "10.0.0.8", "shop", "orders-api", "active", "Lock", "transactionid", "125.5", "4241,4243", "SELECT pg_sleep(1)"},
		{"4242", "appuser", "10.0.0.8", "shop", "orders-api", "active", "Lock", "transactionid", "125.5", "4241,4243", "SELECT pg_sleep(1)"},
	}
	pr := &p1FakeQueryRunner{cols: pcols, rows: prows}
	pe := NewPostgresEngine(pr, core.Target{}, core.Secrets{}, PostgresConfig{Interval: time.Second})
	_ = pe.Start(context.Background())
	pevs, err := pe.Poll(context.Background())
	if err != nil || len(pevs) != 1 {
		t.Fatalf("postgres poll len=%d err=%v", len(pevs), err)
	}
	p := pevs[0]
	if p.Engine != EnginePostgres || p.SPID != 4242 || p.DurationMS != 125.5 || p.Blocker != "4241,4243" || p.WaitType != "transactionid" || p.Database != "shop" || p.AppName != "orders-api" || p.Login != "appuser" || p.ClientHost != "10.0.0.8" {
		t.Fatalf("postgres event mapping=%+v", p)
	}
	if !strings.Contains(pr.queries[0], "pg_stat_activity") || !strings.Contains(pr.queries[0], "pg_backend_pid()") || !strings.Contains(pr.queries[0], "state <> 'idle'") {
		t.Fatalf("postgres query not read-only self-excluding: %s", pr.queries[0])
	}
	perr := &p1FakeQueryRunner{err: errors.New("permission denied for relation pg_stat_activity")}
	pe2 := NewPostgresEngine(perr, core.Target{}, core.Secrets{}, PostgresConfig{})
	_ = pe2.Start(context.Background())
	if _, err := pe2.Poll(context.Background()); err == nil || !strings.Contains(err.Error(), "pg_read_all_stats") || !strings.Contains(err.Error(), "权限") {
		t.Fatalf("postgres permission hint: %v", err)
	}
	if EngineMySQL.Label() != "MySQL" || EngineMySQL.Badge() != "MY" || EnginePostgres.Label() != "PostgreSQL" || EnginePostgres.Badge() != "PG" {
		t.Fatal("mysql/postgres engine labels/badges")
	}
	if len(Modes(EngineMySQL)) != 1 || Modes(EngineMySQL)[0] != ModeProcessList || Modes(EnginePostgres)[0] != ModePGActivity {
		t.Fatal("mysql/postgres modes")
	}
}
