package main

import (
	"context"
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/adapters/tracer"
)

func p0SortValue(ev tracer.TraceEvent, key string) float64 {
	switch key {
	case "cpu":
		return ev.CPUMS
	case "reads":
		return float64(ev.DiskReads)
	case "gets":
		return float64(ev.BufferGets)
	case "exec":
		return float64(ev.Executions)
	case "avg":
		return ev.ComparisonMS()
	case "rows":
		return float64(ev.RowCount)
	case "spid":
		return float64(ev.SPID)
	case "clientpid":
		return float64(ev.ClientPID)
	case "sid":
		return float64(ev.SPID)
	case "dur":
		return ev.DurationMS
	}
	return 0
}

func p0Sorted(evs []tracer.TraceEvent, key string, descending bool) bool {
	for i := 1; i < len(evs); i++ {
		a, b := p0SortValue(evs[i-1], key), p0SortValue(evs[i], key)
		if descending && a < b {
			return false
		}
		if !descending && a > b {
			return false
		}
	}
	return true
}

func TestTracerMultiColumnSortAndHeaderHits(t *testing.T) {
	d := tracerTestWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := d.tracerSessionForTest(tracer.EngineOracle, &fakeTracerEngine{})
	mk := func(id string, cpu, reads, gets int64, exec int64, dur float64, rows, spid int64, clientpid int, sid string) tracer.TraceEvent {
		return tracer.TraceEvent{ID: id, Engine: tracer.EngineOracle, Kind: tracer.KindBatch,
			CPUMS: float64(cpu), LogicalReads: reads, DiskReads: reads, BufferGets: gets, Executions: exec,
			DurationMS: dur, RowCount: rows, SPID: spid, ClientPID: clientpid, SessionID: sid,
			At: time.Date(2026, 12, 12, 2, 30, 0, 0, time.UTC)}
	}
	evs := []tracer.TraceEvent{
		mk("A", 30, 10, 50, 4, 500, 5, 30, 300, "s3"),
		mk("B", 10, 30, 20, 2, 900, 1, 10, 100, "s1"),
		mk("C", 20, 20, 30, 3, 100, 3, 20, 200, "s2"),
	}
	for i := range evs {
		sess.ring.Append(evs[i])
	}
	s := &d.app.tracer
	keys := []string{"cpu", "reads", "gets", "exec", "avg", "rows", "spid", "clientpid", "sid", "dur"}
	for _, key := range keys {
		s.sortKey, s.sortCol, s.sortDir, s.viewCache = "", 0, 0, nil
		d.tracerSortBy(key)
		if s.sortKey != key || s.sortCol != tracerSortColForKey(key) {
			t.Fatalf("sortBy(%s): sortKey=%q sortCol=%d dir=%d", key, s.sortKey, s.sortCol, s.sortDir)
		}
		got := d.tracerView().events
		if len(got) != 3 || !p0Sorted(got, key, true) {
			t.Fatalf("sortBy(%s) first direction not descending: %v", key, []string{got[0].ID, got[1].ID, got[2].ID})
		}
		d.tracerSortBy(key)
		got = d.tracerView().events
		if !p0Sorted(got, key, false) {
			t.Fatalf("sortBy(%s) toggle not ascending: %v", key, []string{got[0].ID, got[1].ID, got[2].ID})
		}
	}
	// Invalid key refused without changing sort state.
	s.sortKey, s.sortCol, s.sortDir = "cpu", 2, -1
	d.tracerSortBy("kind")
	if s.sortKey != "cpu" || s.sortCol != 2 || s.sortDir != -1 {
		t.Fatal("unsortable key changed sort state")
	}

	// Header hit registration: only sortable columns get tracer-sort.
	s.viewCache = nil
	surf, _, ok := newIconBitmap(0, d.px(1400))
	if !ok {
		t.Skip("no DIB")
	}
	defer surf.release()
	d.hits.reset()
	d.paintTracerTable(surf.dc, box(0, 0, d.px(1400), d.px(320)), d.tracerView().events)
	sortKeys := map[string]bool{}
	for _, h := range d.hits.regions {
		if h.action.kind == "tracer-sort" {
			sortKeys[h.action.a] = true
			if !tracerSortableKey(h.action.a) {
				t.Fatalf("unsortable header registered: %q", h.action.a)
			}
		}
	}
	for _, c := range d.tracerColumns(sess.engine) {
		if tracerSortableKey(c.key) && !sortKeys[c.key] {
			t.Fatalf("sortable header %q missing hit", c.key)
		}
		if (c.key == "kind" || c.key == "sql" || c.key == "db" || c.key == "app") && sortKeys[c.key] {
			t.Fatalf("unsortable header %q got hit", c.key)
		}
	}
}

type p0FailTracerEngine struct {
	calls atomic.Int32
	stops atomic.Int32
	err   error
}

func (p *p0FailTracerEngine) Start(context.Context) error { return nil }
func (p *p0FailTracerEngine) Stop(context.Context) error  { p.stops.Add(1); return nil }
func (p *p0FailTracerEngine) Mode() tracer.Mode           { return tracer.ModeXEvents }
func (p *p0FailTracerEngine) Notice() string              { return "" }
func (p *p0FailTracerEngine) Poll(context.Context) ([]tracer.TraceEvent, error) {
	p.calls.Add(1)
	return nil, p.err
}

func TestTracerMSSQLPollBackoffAndStopsAfterThreshold(t *testing.T) {
	oldInterval, oldBackoff := tracerMSSQLPollInterval, tracerPollBackoffUnit
	tracerMSSQLPollInterval, tracerPollBackoffUnit = 5*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { tracerMSSQLPollInterval, tracerPollBackoffUnit = oldInterval, oldBackoff })

	d := tracerTestWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	impl := &p0FailTracerEngine{err: errors.New("mssql: temporary network failure")}
	sess := d.tracerSessionForTest(tracer.EngineMSSQL, impl)
	ctx, cancel := context.WithCancel(context.Background())
	sess.runCtx, sess.cancel = ctx, cancel
	defer d.tracerStop(sess)
	beforeG := runtime.NumGoroutine()
	d.tracerPollLoop(sess, ctx, impl)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && sess.status != tracerFailed {
		time.Sleep(time.Millisecond)
		d.drainPending()
	}
	d.drainPending()
	if sess.status != tracerFailed || sess.lastErr == "" {
		t.Fatalf("MSSQL poll failure did not enter tracerFailed: status=%v err=%q calls=%d", sess.status, sess.lastErr, impl.calls.Load())
	}
	if impl.calls.Load() != 5 {
		t.Fatalf("expected exactly 5 polls before terminal, got %d", impl.calls.Load())
	}
	if impl.stops.Load() != 1 {
		t.Fatalf("tracerFailure should Stop once, got %d", impl.stops.Load())
	}
	time.Sleep(40 * time.Millisecond)
	d.drainPending()
	if impl.calls.Load() != 5 {
		t.Fatalf("poll continued after tracerFailed: calls=%d", impl.calls.Load())
	}
	if runtime.NumGoroutine() > beforeG+1 {
		t.Fatalf("poll goroutine leaked: before=%d after=%d", beforeG, runtime.NumGoroutine())
	}
}
