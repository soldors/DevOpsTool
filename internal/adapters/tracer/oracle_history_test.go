package tracer

import (
	"context"
	"errors"
	"opstool/internal/core"
	"strings"
	"testing"
	"time"
)

func TestOracleHistoryBaselineReuseAndPartial(t *testing.T) {
	row := []string{"1", "7", "30", "2", "2026-01-01 15:00:00", "demo", "host", "app", "", "", "", "", "", "1.2.3", "INACTIVE", "1"}
	r := &fakeRunner{rows: map[string][][]string{"COUNT(*) OVER()": {row}}}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{DeepDiagnostics: true})
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	read := func() string { return strings.Join(e.OracleHistory()["sessions"], " ") }
	refresh := func() { e.history.last = time.Time{}; e.sampleHistory(context.Background(), ModeSQLV, nil) }
	if !strings.Contains(read(), "基线 1") || strings.Contains(read(), "新见") || !strings.Contains(strings.Join(e.OracleHistory()["xids"], ""), "1.2.3") {
		t.Fatal(e.OracleHistory())
	}
	row[2], row[15] = "31", "2"
	refresh()
	if !strings.Contains(read(), "失败") || strings.Contains(read(), "疑似断开") {
		t.Fatal(read())
	}
	row[15] = "1"
	refresh()
	if !strings.Contains(read(), "7,30") || !strings.Contains(read(), "7,31") || strings.Count(read(), "新见") != 1 {
		t.Fatal(read())
	}
	e.useV = true
	r.rows = nil
	refresh()
	if strings.Count(read(), "疑似断开") != 1 || !strings.Contains(read(), "仅当前实例") {
		t.Fatal(read())
	}
}

func TestOracleHistoryActiveAndRACBlocker(t *testing.T) {
	row := oracleActiveRow("7", "7")
	row[0], row[14] = "1", "2"
	row = append(row, "6", "", "", "123", "", "", "", "", "login", "22", "ABC", "4", "1", "3.4.5")
	blocker := append([]string(nil), row...)
	blocker[0], blocker[15], blocker[36] = "2", "", "5"
	r := &fakeRunner{rows: map[string][][]string{"LEFT JOIN gv$sql q": {row, blocker}}}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{DeepDiagnostics: true})
	e.SetMode(ModeSessionV)
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	events := e.TakeInitialSessions()
	if len(events) != 2 || events[0].Raw["XID"] != "3.4.5" || events[0].Raw["CON_ID"] != "4" || events[0].Fingerprint == events[1].Fingerprint {
		t.Fatal(events)
	}
	lines := strings.Join(e.OracleHistory()["waits"], " ")
	if !strings.Contains(lines, "SID 7@2 C5") || !strings.Contains(lines, "SID 7@1 C4") {
		t.Fatal(lines)
	}
	if !strings.Contains(r.queries[0], "q.con_id=s.con_id LEFT JOIN gv$transaction") || !strings.Contains(r.queries[0], "t.inst_id=s.inst_id") {
		t.Fatal(r.queries)
	}
	_, _ = e.ReadBindings(context.Background(), events[0])
	if !strings.Contains(r.queries[len(r.queries)-1], "b.con_id=4") {
		t.Fatal(r.queries)
	}
}

func TestOraclePlanComparisonScopesAndCounters(t *testing.T) {
	ev := TraceEvent{Engine: EngineOracle, InstanceID: 1, SQLID: "a", Raw: map[string]string{"PLAN": "12", "CON_ID": "3"}, OracleSample: "增量", DurationMS: 8, Executions: 2}
	other := ev
	other.Raw = map[string]string{"PLAN": "13", "CON_ID": "4"}
	rac := other
	rac.InstanceID = 2
	rac.Raw = map[string]string{"PLAN": "14", "CON_ID": "3"}
	events := []TraceEvent{ev, other, rac}
	if !strings.Contains(strings.Join(OraclePlanComparison(events), ""), "暂无") {
		t.Fatal(events)
	}
	cumulative := ev
	cumulative.OracleSample = "游标累计"
	cumulative.DurationMS = 9999
	changed := ev
	changed.Raw = map[string]string{"PLAN": "15", "CON_ID": "3"}
	result := strings.Join(OraclePlanComparison(append(events, cumulative, changed)), " ")
	if strings.Count(result, "均耗 4.00") != 2 || strings.Contains(result, "PLAN 13") || strings.Contains(result, "PLAN 14") {
		t.Fatal(result)
	}
}

type historyDeniedRunner struct{ fakeRunner }

func (r *historyDeniedRunner) StreamQuery(ctx context.Context, target core.Target, secrets core.Secrets, q string, emit func([]string, []string) error) (int, error) {
	if strings.Contains(q, "s.con_id") {
		return 0, errors.New("ORA-00904: S.CON_ID")
	}
	if strings.Contains(q, "$transaction") {
		return 0, errors.New("ORA-00942")
	}
	return r.fakeRunner.StreamQuery(ctx, target, secrets, q, emit)
}
func TestOracleHistoryLegacyAndDenied(t *testing.T) {
	r := &historyDeniedRunner{}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{DeepDiagnostics: true})
	e.SetMode(ModeSessionV)
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !e.legacy || !e.noTx || e.useV || !strings.Contains(e.OracleHistory()["xids"][0], "未关联") {
		t.Fatal(e.OracleHistory(), r.queries)
	}
}
