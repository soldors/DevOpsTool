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
