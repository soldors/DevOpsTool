package main

import (
	"testing"

	"opstool/internal/adapters/tracer"
)

func TestCompatTracerViewStaysIncrementalAfterRingWrap(t *testing.T) {
	d := tracerTestWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := d.tracerSessionForTest(tracer.EngineMSSQL, &fakeTracerEngine{})
	sess.ring = tracer.NewRing(3)
	for i := 0; i < 3; i++ {
		sess.ring.Append(msEvent(int64(i+1), float64(100+i), "SELECT "+itoa(i)))
	}
	d.app.tracer.filter = tracer.FilterSpec{}
	c1 := d.tracerView()
	if c1 == nil || c1.total != 3 || len(c1.events) != 3 {
		t.Fatalf("initial view total=%d events=%d", c1.total, len(c1.events))
	}
	sess.ring.Append(msEvent(5, 900, "SELECT fifth"))
	c2 := d.tracerView()
	if c2 != c1 {
		t.Fatal("ring wrap discarded incremental view cache (full rebuild)")
	}
	if c2.total != 3 || len(c2.events) != 3 {
		t.Fatalf("wrapped view total=%d events=%d want 3", c2.total, len(c2.events))
	}
	if c2.events[0].SPID != 2 || c2.events[2].SPID != 5 {
		t.Fatalf("wrapped window ids=%d..%d want 2..5", c2.events[0].SPID, c2.events[2].SPID)
	}
}

func TestTracerViewClearAndRefillBeforeRepaint(t *testing.T) {
	for _, n := range []int{2, 3} {
		d := &nativeWindow{app: &appState{}}
		r := tracer.NewRing(4)
		d.app.tracer.sessions = []*tracerSession{{ring: r, status: tracerRecording}}
		r.Append(tracer.TraceEvent{ID: "old-a", SQL: "SELECT old", DurationMS: 900},
			tracer.TraceEvent{ID: "old-b", SQL: "SELECT old"})
		_ = d.tracerTopSQL()

		// No intermediate paint or manual cache invalidation between Clear and refill.
		r.Clear()
		fresh := []tracer.TraceEvent{{ID: "a", SQL: "SELECT fresh"}, {ID: "b", SQL: "SELECT fresh"}, {ID: "c", SQL: "SELECT fresh"}}
		r.Append(fresh[:n]...)
		view := d.tracerView()
		if len(view.events) != n || view.events[0].ID != "a" || view.events[n-1].ID != fresh[n-1].ID || view.slow != 0 {
			t.Errorf("refill %d: stale events or stats, rows=%d slow=%d", n, len(view.events), view.slow)
		}
		if top := d.tracerTopSQL(); len(top) != 1 || top[0].Sample != "SELECT fresh" {
			t.Errorf("refill %d: stale Top SQL: %+v", n, top)
		}
		r.Append(tracer.TraceEvent{ID: "next", SQL: "SELECT next"})
		if next := d.tracerView(); next != view || len(next.events) != n+1 || next.events[n].ID != "next" {
			t.Errorf("refill %d: incremental updates did not resume", n)
		}
	}
}
