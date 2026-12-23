package tracer

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestOracleCoverageWideWindow(t *testing.T) {
	ctx := context.Background()
	const n = 1600
	rows := make([][]string, n)
	for i := range rows {
		rows[i] = oracleSQLRowFor(int64(i%2+1), 0, 50, 1, 1, 1, fmt.Sprintf("q%012d", i/2))
	}
	r := &fakeRunner{rows: map[string][][]string{"FROM gv$sql q": rows}}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{})
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	for i, row := range rows {
		row[4] = fmt.Sprint(51 + i%3)
	}
	events, err := e.Poll(ctx)
	if err != nil || len(events) != n {
		t.Fatal(len(events), err)
	}
	ids := map[string]bool{}
	var calls int64
	for _, ev := range events {
		ids[ev.SQLID] = true
		calls += ev.Executions
	}
	if len(ids) != 800 || calls != 3199 {
		t.Fatal(len(ids), calls)
	}
	t.Logf("fixture SQL IDs %d/800, executions %d/3199", len(ids), calls)
	if again, err := e.Poll(ctx); err != nil || len(again) != 0 {
		t.Fatal(len(again), err)
	}
	report := strings.Join(e.SQLCoverage(), " ")
	if !strings.Contains(report, "3199") || !strings.Contains(report, "800 个") {
		t.Fatal(report)
	}
}

func TestOracleCoverageBackfillWithoutNewExecutions(t *testing.T) {
	ctx := context.Background()
	row := append(oracleSQLRowFor(1, 0, 30, 1, 1, 1, "abc"), "1000")
	r := &fakeRunner{rows: map[string][][]string{"FROM gv$sql q": {row}}}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{})
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	row[4] = "32"
	events, err := e.Poll(ctx)
	if err != nil || len(events) != 1 || events[0].SQL != "" || events[0].Executions != 2 {
		t.Fatal(events, err)
	}
	ring := NewRing(10)
	ring.Append(TraceEvent{ID: "old/1", SQLID: "abc"})
	events[0].ID = "new/1"
	ring.Append(events...)
	r.rows["a.sql_fulltext"] = [][]string{{"abc", "select 1 from dual"}}
	if again, err := e.Poll(ctx); err != nil || len(again) != 0 {
		t.Fatal(again, err)
	}
	ring.FillOracleText("new/", e.TakeSQLText())
	snapshot := ring.Snapshot()
	if ring.Total() != 2 || snapshot[0].SQL != "" || snapshot[1].SQL != "select 1 from dual" || snapshot[1].Executions != 2 || len(e.TakeSQLText()) != 0 {
		t.Fatal(snapshot)
	}
	row[4] = "33"
	delete(r.rows, "a.sql_fulltext")
	again, err := e.Poll(ctx)
	if err != nil || len(again) != 1 || again[0].SQL != snapshot[1].SQL || again[0].Executions != 1 {
		t.Fatal(again, err)
	}
}

func TestOracleCoverageFailedRoundPreservesBaseline(t *testing.T) {
	ctx := context.Background()
	row := oracleSQLRowFor(1, 0, 30, 1, 1, 1, "abc")
	r := &fakeRunner{rows: map[string][][]string{"FROM gv$sql q": {row}}}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{RowLimit: 1})
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	row[4] = "32"
	r.rows["FROM gv$sql q"] = [][]string{row, row}
	if _, err := e.Poll(ctx); err == nil {
		t.Fatal("silent truncation")
	}
	r.rows["FROM gv$sql q"] = [][]string{row}
	row[4] = "35"
	events, err := e.Poll(ctx)
	if err != nil || len(events) != 1 || events[0].Executions != 5 {
		t.Fatal(events, err)
	}
}

func TestOracleCoverageLatePollAndTextExpiry(t *testing.T) {
	ctx := context.Background()
	r := &fakeRunner{rows: map[string][][]string{}}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{})
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	e.sqlRun.last = time.Now().Add(-90 * time.Second)
	row := oracleSQLRowFor(1, 0, 88, 1, 1, 1, "abc")
	row[19] = ""
	r.rows["FROM gv$sql q"] = [][]string{row}
	events, err := e.Poll(ctx)
	if err != nil || len(events) != 1 || events[0].OracleSample != "游标累计" || events[0].SQLID != "abc" {
		t.Fatal(events, err)
	}
	if !strings.Contains(r.queries[1], "(60 / 86400)") {
		t.Fatal(r.queries[1])
	}
	for i := 0; i < 6; i++ {
		evs, err := e.Poll(ctx)
		if err != nil || len(evs) != 0 {
			t.Fatal(evs, err)
		}
	}
	bodyCalls := 0
	for _, q := range r.queries {
		if strings.Contains(q, "a.sql_fulltext") {
			bodyCalls++
		}
	}
	report := strings.Join(e.SQLCoverage(), " ")
	if bodyCalls != 5 || !strings.Contains(report, "超窗间隔 1 次") || !strings.Contains(report, "确认执行增量 0 次") || !strings.Contains(report, "队列溢出 1 次") {
		t.Fatal(bodyCalls, report)
	}
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.sqlRun.seen) != 0 || e.sqlRun.pendingLost != 0 {
		t.Fatal("statistics crossed runs")
	}
}
