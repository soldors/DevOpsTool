package tracer

import (
	"context"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestOracleMetadataAndPID(t *testing.T) {
	for s, want := range map[string]int{"123": 123, " 123:456 ": 123, "": 0, "-1": 0, "0": 0, "abc": 0, "123x": 0, "999999999999999999": 0} {
		if got := oracleClientPID(s); got != want {
			t.Errorf("pid %q=%d want %d", s, got, want)
		}
	}
	ctx := context.Background()
	for _, idle := range []bool{true, false} {
		row := oracleActiveRow("2666", "")
		row[23] = "3348:92"
		if idle {
			row[3] = "INACTIVE"
			row = append(row, "20261221101010")
		}
		row = append(row, "6", "45", "37", "900", "45", "3", "45", "3", "2026-01-01 11:22:33", "8888", "112")
		r := &fakeRunner{rows: map[string][][]string{"FROM gv$session s": {row}, "FROM all_procedures": {{"45", "3", "DEMO", "PK_TEST", "RUN", "PACKAGE"}}}}
		e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{IncludeRecentIdle: idle})
		e.SetMode(ModeSessionV)
		if err := e.Start(ctx); err != nil {
			t.Fatal(err)
		}
		events := e.TakeInitialSessions()
		if len(events) != 1 {
			t.Fatal(events)
		}
		ev := events[0]
		if ev.ClientPID != 3348 || ev.Raw["PROGRAM_NAME"] != "PACKAGE DEMO.PK_TEST" || ev.Raw["LINE"] != "37" || ev.Raw["PORT"] != "8888" || OracleCommand(ev) != "UPDATE" || !IsProcedureEvent(ev) {
			t.Fatal(ev)
		}
		if idle && ev.Raw["ENTRY"] != "" || !idle && ev.Raw["ENTRY_NAME"] != "PACKAGE DEMO.PK_TEST.RUN" {
			t.Fatal(ev.Raw)
		}
	}
}
func TestOraclePlanAndPerfDelta(t *testing.T) {
	ctx := context.Background()
	row := append(oracleSQLRowFor(1, 0, 4, 50, 20, 30, "abc"), "50", "3", "0", "0", "2", "500", "30", "20", "100")
	r := &fakeRunner{rows: map[string][][]string{"FROM gv$sql q": {row}}}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{})
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	row[3], row[4], row[11], row[24], row[25] = "333", "5", "9", "5", "800"
	evs, err := e.Poll(ctx)
	if err != nil || len(evs) != 1 {
		t.Fatal(evs, err)
	}
	raw := evs[0].Raw
	for k, want := range map[string]string{"PREV_PLAN": "12345", "PLAN": "333", "FETCHES": "6", "PARSES": "3", "IO_US": "300", "LAST_ACTIVE": "2026-12-12 02:30:00"} {
		if raw[k] != want {
			t.Fatal(k, raw)
		}
	}
	if evs[0].Executions != 1 {
		t.Fatal(evs)
	}
}
func TestOracleTransactionSnapshot(t *testing.T) {
	r := &fakeRunner{rows: map[string][][]string{"JOIN gv$transaction": {{"1", "22", "33", "TEST", "BOX", "APP", "INACTIVE", "123", "2026-12-01", "61", "5", "1", "1.2.3"}}}}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{})
	lines, err := e.ReadTransactions(context.Background())
	if err != nil || len(lines) != 3 || !strings.Contains(lines[1], "长事务 61 秒") || !strings.Contains(lines[2], "INACTIVE") {
		t.Fatal(lines, err)
	}
}

func TestOracleInvocationAndServerPID(t *testing.T) {
	ev := TraceEvent{Engine: EngineOracle, SQL: "BEGIN :ret := hr.pkg.f(:x); end;", SPID: 123, InstanceID: 2, Raw: map[string]string{"SERIAL#": "45"}}
	if OracleInvocation(ev) != "hr.pkg.f" {
		t.Fatal(OracleInvocation(ev))
	}
	r := &fakeRunner{rows: map[string][][]string{"JOIN gv$process": {{"999"}}}}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{})
	if e.ReadServerPID(context.Background(), ev) != "999" || !strings.Contains(r.queries[0], "s.inst_id=2 AND s.sid=123 AND s.serial#=45") {
		t.Fatal(r.queries)
	}
}
