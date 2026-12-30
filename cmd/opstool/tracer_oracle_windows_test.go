package main

import (
	"context"
	"errors"
	"opstool/internal/adapters/tracer"
	"testing"
	"time"
)

type oracleTestReader struct{ fakeTracerEngine }

func (*oracleTestReader) ReadBindings(context.Context, tracer.TraceEvent) ([]tracer.Param, error) {
	return []tracer.Param{{Name: ":1", Value: "test-value"}}, nil
}
func TestTracerOracleBindingIsolation(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	s := d.tracerSessionForTest(tracer.EngineOracle, &oracleTestReader{})
	s.runCtx, s.cancel = context.WithCancel(context.Background())
	defer d.tracerStop(s)
	ev := tracer.TraceEvent{Engine: tracer.EngineOracle, SQLID: "abc", ID: "sample", InstanceID: 1, At: time.Now()}
	s.ring.Append(ev)
	d.app.tracer.selected = 0
	d.app.tracer.detailTab = 1
	d.paintTracerParams(0, box(0, 0, 660, 180), []tracer.TraceEvent{ev})
	if tracerHits(d)["tracer-oracle-binds"] != 1 {
		t.Fatal("missing bind lookup")
	}
	d.dispatch(act("tracer-oracle-binds", "", 0))
	for until := time.Now().Add(time.Second); s.binds.loading && time.Now().Before(until); {
		time.Sleep(time.Millisecond)
		d.drainPending()
	}
	if len(s.binds.params) != 1 || len(s.ring.Snapshot()[0].Params) != 0 {
		t.Fatal("transient sample missing or leaked into ring")
	}
	d.tracerStop(s)
	if len(s.binds.params) != 0 {
		t.Fatal("binds retained after stop")
	}
}
func TestTracerOracleRejectLateStart(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	impl := &fakeTracerEngine{}
	s := d.tracerSessionForTest(tracer.EngineOracle, impl)
	s.runCtx, s.cancel = context.WithCancel(context.Background())
	old := s.runCtx
	d.tracerStop(s)
	d.tracerStarted(s, old, impl, nil)
	if s.status != tracerStopped {
		t.Fatal("stale start resurrected trace")
	}
	s.runCtx, s.cancel = context.WithCancel(context.Background())
	s.impl = impl
	d.tracerStarted(s, s.runCtx, impl, errors.New("ORA-00904"))
	if s.status != tracerFailed || s.impl != nil || s.lastErr != "ORA-00904" {
		t.Fatal("startup failure swallowed")
	}
}

type oraclePollFailure struct{ fakeTracerEngine }

func (*oraclePollFailure) Poll(context.Context) ([]tracer.TraceEvent, error) {
	return nil, errors.New("ORA-01031")
}
func TestTracerOraclePollFailureStopsRecording(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	impl := &oraclePollFailure{}
	sess := d.tracerSessionForTest(tracer.EngineOracle, impl)
	sess.runCtx, sess.cancel = context.WithCancel(context.Background())
	defer d.tracerStop(sess)
	d.tracerPollLoop(sess, sess.runCtx, impl)
	for until := time.Now().Add(4 * time.Second); time.Now().Before(until) && sess.status == tracerRecording; {
		time.Sleep(10 * time.Millisecond)
		d.drainPending()
	}
	if sess.status != tracerFailed || sess.lastErr != "ORA-01031" || sess.impl != nil || impl.stopped != 1 {
		t.Fatalf("poll failure: status=%v err=%q", sess.status, sess.lastErr)
	}
}
