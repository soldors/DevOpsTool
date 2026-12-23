package tracer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestOracleQueryContract(t *testing.T) {
	for _, local := range []bool{true, false} {
		sql := strings.ToLower(BuildOracleSQLQuery(OracleConfig{}, local))
		sess := strings.ToLower(BuildOracleSessionQuery(OracleConfig{}, local, 0))
		if strings.Contains(sql, "q.username") || strings.Contains(sql, "q.machine") || strings.Contains(sql, "fetch first") || !strings.Contains(sql, "q.module is null") || strings.Contains(sql, "rownum") || strings.Contains(sql, "sql_fulltext") || !strings.Contains(sql, "lengthb(q.sql_text)") {
			t.Fatal(sql)
		}
		if !strings.Contains(sess, "s.status = 'active'") || !strings.Contains(sess, "s.sql_exec_start") || !strings.Contains(sess, "s.module is null") || !strings.Contains(sess, "sys_context('userenv','sid')") {
			t.Fatal(sess)
		}
	}
}
func TestOracleBindingsClientAndStats(t *testing.T) {
	r := &fakeRunner{rows: map[string][][]string{
		"FROM gv$sql_bind_capture": {{"abc", "2", ":1", "1", "2", "NUMBER", "42", "2026-12-01 00:00:00", "YES"}, {"abc", "2", ":2", "2", "1", "VARCHAR2", "", "", "NO"}},
		"FROM gv$session":          {{"3", "10", "alice", "box", "client", "", "", "abc", "2"}, {"4", "10", "other", "box2", "app", "abc", "2", "", ""}},
	}}
	e := NewOracleEngine(r, core.Target{}, core.Secrets{}, OracleConfig{})
	ev := TraceEvent{Engine: EngineOracle, SQLID: "abc", InstanceID: 3, ChildNumber: 2, OracleSample: "增量", Executions: 3, DurationMS: 900, AvgDurationMS: 300}
	events := []TraceEvent{ev}
	e.addOracleClients(context.Background(), events)
	if events[0].Login != "alice" || events[0].SessionID != "10" {
		t.Fatal(events)
	}
	params, err := e.ReadBindings(context.Background(), ev)
	if err != nil || len(params) != 2 || params[0].Value != "42" || params[0].CapturedAt == "" || params[1].Value != "未捕获" || !strings.Contains(r.queries[1], "b.inst_id = 3") {
		t.Fatalf("binds %+v %v", params, err)
	}
	r.rows["FROM gv$session"] = append(r.rows["FROM gv$session"], []string{"3", "20", "bob", "box", "app", "abc", "2", "", ""})
	events[0] = ev
	e.addOracleClients(context.Background(), events)
	if events[0].Login != "" {
		t.Fatal("ambiguous client assigned")
	}
	if (FilterSpec{SlowOnly: true, SlowMS: 500}).Match(ev) || CountSlow(events, 500) != 0 {
		t.Fatal("sum mistaken for slow execution")
	}
	top := AggregateTopSQL(append(events, TraceEvent{Engine: EngineOracle, SQLID: "abc", OracleSample: "会话采样", DurationMS: 4000}))
	if len(top) != 1 || top[0].Calls != 3 || top[0].AvgMS() != 300 {
		t.Fatal(top)
	}
}
func TestOracleRACBlockersAndInvalidRow(t *testing.T) {
	chain := oracleChains([]oracleSessionRow{{inst: 1, sid: 9, username: "wrong"}, {inst: 2, sid: 9, username: "right"}, {inst: 1, sid: 8, blockInst: 2, blockSID: 9}})[oracleSID{1, 8}]
	if !strings.Contains(chain, "right") || strings.Contains(chain, "wrong") {
		t.Fatal(chain)
	}
	r := &oracleViewsRunner{view: "session", sample: [][]string{make([]string, 24)}}
	e := NewOracleEngine(r, core.Target{}, core.Secrets{}, OracleConfig{})
	e.SetMode(ModeSessionV)
	if e.Start(context.Background()) == nil {
		t.Fatal("short row accepted")
	}
}

func TestOracleInvalidIdentifierIsNotPermissionFallback(t *testing.T) {
	r := &oracleViewsRunner{view: "sql", globalErr: errors.New("ORA-00904: invalid identifier")}
	e := NewOracleEngine(r, core.Target{}, core.Secrets{}, OracleConfig{})
	if err := e.Start(context.Background()); err == nil || r.local != 0 || e.running {
		t.Fatal("invalid SQL silently accepted")
	}
}

func TestOracleOptionalViewsFallback(t *testing.T) {
	r := &oracleViewsRunner{view: "session", globalErr: errors.New("ORA-00942"), sample: [][]string{{"1", "10", "HR", "client", "app", "abc", "2", "", ""}}}
	e := NewOracleEngine(r, core.Target{}, core.Secrets{}, OracleConfig{})
	ev := TraceEvent{Engine: EngineOracle, SQLID: "abc", InstanceID: 1, ChildNumber: 2}
	batch := []TraceEvent{ev}
	e.addOracleClients(context.Background(), batch)
	if batch[0].Login != "HR" || e.useV || r.local != 1 || r.global != 1 {
		t.Fatal("client fallback lost or changed SQL scope")
	}
	r.view = "sql_bind_capture"
	r.sample = [][]string{{"abc", "2", ":1", "1", "2", "NUMBER", "42", "", "YES"}}
	params, err := e.ReadBindings(context.Background(), ev)
	if err != nil || len(params) != 1 || r.local != 2 || r.global != 2 {
		t.Fatal("binding fallback failed", err)
	}
}
