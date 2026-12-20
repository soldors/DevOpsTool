package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/tracer"
)

func TestTracerOracleTraceReplayUI(t *testing.T) {
	surface := testOffscreenSurface(t, 2100)
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			d := uiGateWindow(dpi, dark)
			d.app.module = moduleTrace
			d.app.tracer = newTracerState()
			d.app.tracer.sidebarTab = 2
			d.loadOracleTrace("sample.trc", []tracer.TraceEvent{{Engine: tracer.EngineOracle, ID: "trc:1", OracleSample: "SQL Trace", SQLID: "abc", SQL: "SELECT 1 FROM dual", Executions: 1, DurationMS: 123, CPUMS: 60}})
			s := d.app.tracer.activeSession()
			paint := func() { d.hits.reset(); d.paintTracer(surface.dc, box(0, 0, d.px(1000), d.px(680))) }
			paint()
			if s.status != tracerReplay || s.eventCount() != 1 || tracerHits(d)["tracer-oracle-menu"] != 1 || tracerHits(d)["tracer-import-trc"] != 1 {
				t.Fatalf("replay controls %+v", tracerHits(d))
			}
			d.tracerDispatch(act("tracer-start", "", 0))
			if s.status != tracerReplay {
				t.Fatal("offline tab started a live trace")
			}
			d.oracleRank(s, "cpu")
			paint()
			if !s.diag.open || !strings.Contains(strings.Join(s.diag.lines, " "), "abc") || len(s.diag.wrapped) == 0 {
				t.Fatal("rank not painted")
			}
			d.tracerDispatch(act("tracer-detail-tab", "", 1))
			paint()
			if s.diag.open {
				t.Fatal("cannot return from diagnostic")
			}
			d.painter.release()
		}
	}
}

func TestTracerOracleExitStopsCapture(t *testing.T) {
	d := tracerTestWindow(t)
	defer d.painter.release()
	s := d.tracerSessionForTest(tracer.EngineOracle, &fakeTracerEngine{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &oracleCapture{owner: s, cancel: cancel, done: make(chan struct{})}
	d.app.tracer.capture = c
	go func() {
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
		close(c.done)
	}()
	d.tracerStopAllOnExit()
	if ctx.Err() == nil || s.status != tracerStopped {
		t.Fatal("exit left trace running")
	}
}
