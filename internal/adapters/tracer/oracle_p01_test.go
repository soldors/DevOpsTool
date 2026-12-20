package tracer

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

// Script the two main Oracle views independently of optional metadata queries.
type oracleViewsRunner struct {
	fakeRunner
	view                string
	globalErr, localErr error
	global, local       int
	sample              [][]string
}

func (r *oracleViewsRunner) StreamQuery(_ context.Context, _ core.Target, _ core.Secrets, query string, emit func([]string, []string) error) (int, error) {
	sql := strings.Join(strings.Fields(strings.ToLower(query)), " ") + " "
	var err error
	switch {
	case strings.Contains(sql, "from gv$"+r.view+" "):
		r.global++
		err = r.globalErr
	case strings.Contains(sql, "from v$"+r.view+" "):
		r.local++
		err = r.localErr
	default:
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	for i, row := range r.sample {
		if err := emit(nil, row); err != nil {
			return i, err
		}
	}
	return len(r.sample), nil
}

func TestOracleFallbackAndExecutionAverage(t *testing.T) {
	ctx := context.Background()
	row := oracleSQLRowFor(0, 0, 100, 500000, 100000, 900, "abc123")
	row[19] = "SELECT * FROM employees"
	r := &oracleViewsRunner{view: "sql", globalErr: errors.New("ORA-00942: table or view does not exist"), sample: [][]string{row}}
	e := NewOracleEngine(r, core.Target{}, core.Secrets{}, OracleConfig{})
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer e.Stop(ctx)
	if r.global != 1 || r.local != 1 {
		t.Fatalf("baseline queries: global=%d local=%d", r.global, r.local)
	}
	row[4], row[5] = "103", "800000"
	got, err := e.Poll(ctx)
	if err != nil || len(got) != 1 {
		t.Fatalf("poll: %v events=%+v", err, got)
	}
	if ev := got[0]; ev.Executions != 3 || ev.DurationMS != 300 || ev.AvgDurationMS != 100 {
		t.Fatalf("expected 3 executions totaling 300ms, average 100ms: %+v", ev)
	}
	if r.global != 1 || r.local != 2 {
		t.Fatalf("fallback not retained: global=%d local=%d", r.global, r.local)
	}
}

func TestOracleStartRejectsInaccessibleViews(t *testing.T) {
	for _, tc := range []struct {
		view string
		mode Mode
	}{{"sql", ModeSQLV}, {"session", ModeSessionV}} {
		t.Run(tc.view, func(t *testing.T) {
			denied := errors.New("ORA-01031: insufficient privileges")
			r := &oracleViewsRunner{view: tc.view, globalErr: denied, localErr: denied}
			e := NewOracleEngine(r, core.Target{}, core.Secrets{}, OracleConfig{})
			e.SetMode(tc.mode)
			if err := e.Start(context.Background()); err == nil {
				t.Fatal("start succeeded without access to either view")
			}
			if r.global != 1 || r.local != 1 {
				t.Fatalf("permission probes: global=%d local=%d", r.global, r.local)
			}
		})
	}
}

func oracleActiveRow(sid, blocker string) []string {
	return []string{"0", sid, "90", "ACTIVE", "HR", "client", "app", "", "", "orcl",
		"enq: TX - row lock contention", "Application", "WAITING", "2", "0", blocker,
		"abc123", "0", "5", "3000", "5000", "10", "1", "0", "UPDATE employees SET salary=1"}
}

func TestOracleSessionFallbackAndBlockingChain(t *testing.T) {
	ctx := context.Background()
	r := &oracleViewsRunner{view: "session", globalErr: errors.New("ORA-01031: insufficient privileges")}
	e := NewOracleEngine(r, core.Target{}, core.Secrets{}, OracleConfig{})
	e.SetMode(ModeSessionV)
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer e.Stop(ctx)
	if r.global != 1 || r.local != 1 {
		t.Fatalf("baseline queries: global=%d local=%d", r.global, r.local)
	}
	idle := oracleActiveRow("4", "")
	idle[3], idle[18] = "INACTIVE", "1800"
	r.sample = [][]string{idle, oracleActiveRow("3", "2"), oracleActiveRow("2", "1"), oracleActiveRow("1", "")}
	events, err := e.Poll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r.global != 1 || r.local != 2 {
		t.Fatalf("fallback not retained: global=%d local=%d", r.global, r.local)
	}
	var chain string
	for _, ev := range events {
		if ev.SPID == 4 {
			t.Fatal("idle session counted as active")
		}
		if ev.SPID == 3 {
			chain = ev.Blocker
		}
	}
	for _, sid := range []string{"1", "2", "3"} {
		if !strings.Contains(chain, sid) {
			t.Fatalf("incomplete chain for SID 3: %q", chain)
		}
	}
	r.sample = [][]string{oracleActiveRow("1", "2"), oracleActiveRow("2", "1")}
	done := make(chan error, 1)
	go func() { _, err := e.Poll(ctx); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cyclic blockers stalled poll")
	}
}
