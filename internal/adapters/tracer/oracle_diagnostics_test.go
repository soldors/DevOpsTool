package tracer

import (
	"context"
	"opstool/internal/core"
	"strings"
	"testing"
)

func TestOracleDiagnosticScope(t *testing.T) {
	r := &fakeRunner{rows: map[string][][]string{
		"FROM gv$sql_plan":      {{"54321", "1", "1", "TABLE ACCESS", "FULL", "HR", "EMP", "12", "90", "a", "b"}},
		"JOIN gv$locked_object": {{"2", "1", "33", "HR", "EMP", "TABLE", "3"}},
	}}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{})
	ev := TraceEvent{Engine: EngineOracle, SQLID: "abc", ChildNumber: 4, InstanceID: 2, SPID: 7, Raw: map[string]string{"SERIAL#": "123"}, SQL: "must never execute"}
	for _, locked := range []bool{true, false} {
		lines, err := e.ReadDiagnostic(context.Background(), ev, locked)
		q := r.queries[len(r.queries)-1]
		if err != nil || len(lines) < 2 || !strings.Contains(lines[1], "HR.EMP") || !strings.Contains(q, "q.inst_id=2") || strings.Contains(q, ev.SQL) {
			t.Fatalf("%v %v %s", lines, err, q)
		}
		if locked && !strings.Contains(q, "q.serial#=123") || !locked && !strings.Contains(q, "child_number=4") {
			t.Fatal(q)
		}
	}
	if len(r.execs) != 0 {
		t.Fatal("diagnostics must be read-only")
	}
}
func TestOracleRankMetrics(t *testing.T) {
	evs := []TraceEvent{
		{Engine: EngineOracle, SQLID: "a", Executions: 3, DurationMS: 900, CPUMS: 5, DiskReads: 60},
		{Engine: EngineOracle, SQLID: "b", Executions: 1, DurationMS: 550, CPUMS: 50, DiskReads: 2},
		{Engine: EngineOracle, SQLID: "c", OracleSample: "会话采样", DurationMS: 9999},
	}
	for metric, want := range map[string]string{"cpu": "b", "disk": "a", "slow": "b", "elapsed": "a"} {
		got := RankOracle(evs, metric, 500)
		if len(got) == 0 || got[0].SQLID != want || metric == "slow" && len(got) != 1 {
			t.Fatal(metric, got)
		}
	}
}
