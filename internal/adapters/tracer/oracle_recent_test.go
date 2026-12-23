package tracer

import (
	"context"
	"opstool/internal/core"
	"strings"
	"testing"
)

func TestOracleRecentIdle(t *testing.T) {
	cfg := OracleConfig{IncludeRecentIdle: true}
	for _, useV := range []bool{true, false} {
		q := BuildOracleSessionQuery(cfg, useV, 0)
		for _, want := range []string{"prev_sql_id", "prev_child_number", "prev_exec_id", "prev_exec_start", "last_call_et <= 3"} {
			if !strings.Contains(q, want) || strings.Contains(q, "%!") {
				t.Fatal(q)
			}
		}
		if strings.Contains(BuildOracleSessionQuery(OracleConfig{}, useV, 0), "prev_sql_id") {
			t.Fatal("changed default sampling")
		}
	}
	r := &oracleViewsRunner{view: "session"}
	ctx := context.Background()
	e := NewOracleEngine(r, core.Target{}, core.Secrets{}, cfg)
	e.SetMode(ModeSessionV)
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer e.Stop(ctx)
	row := append(oracleActiveRow("1", ""), "20261221101010")
	row[3] = "INACTIVE"
	r.sample = [][]string{row}
	poll := func(n int) []TraceEvent {
		t.Helper()
		got, err := e.Poll(ctx)
		if err != nil || len(got) != n {
			t.Fatalf("expected %d: %+v %v", n, got, err)
		}
		return got
	}
	ev := poll(1)[0]
	if ev.OracleSample != OraclePreviousSample || ev.DurationMS != 0 || ev.Slow || ev.WaitType != "" || csvRow(ev)[3] != "" {
		t.Fatal(ev)
	}
	poll(0)
	row[20] = "5001"
	poll(1)
	row[3] = "ACTIVE"
	poll(1)
	row[3] = "INACTIVE"
	poll(0)
	row[2] = "91"
	poll(1)
}

func TestOracleHostProbeAndLiveFilter(t *testing.T) {
	ctx := context.Background()
	row := append(oracleActiveRow("2666", ""), "20261221101010")
	row[3], row[5] = "INACTIVE", "WORKGROUP\\WIN-V0JV7MEKRD3"
	r := &fakeRunner{rows: map[string][][]string{"FROM gv$session s": {row}}}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{})
	e.SetMode(ModeSessionV)
	e.SetRecentHost("WIN-V0JV7MEKRD3")
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	first := e.TakeInitialSessions()
	if len(first) != 1 || first[0].OracleSample != OraclePreviousSample || len(e.TakeInitialSessions()) != 0 {
		t.Fatal(first)
	}
	if !strings.Contains(r.queries[0], "INSTR(UPPER(s.machine), UPPER('WIN-V0JV7MEKRD3'))") {
		t.Fatal(r.queries)
	}
	if batch, err := e.Poll(ctx); err != nil || len(batch) != 0 {
		t.Fatal(batch, err)
	}
	e.SetRecentHost("")
	if batch, err := e.Poll(ctx); err != nil || len(batch) != 0 || strings.Contains(r.queries[2], "prev_sql_id") {
		t.Fatal(batch, err)
	}
	e.SetRecentHost("WIN-V0JV7MEKRD3")
	row[20] = "5001"
	if batch, err := e.Poll(ctx); err != nil || len(batch) != 1 {
		t.Fatal(batch, err)
	}
}
