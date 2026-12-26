package main

import (
	"testing"

	"opstool/internal/adapters/tracer"
)

func TestCompatTracerViewStaysIncrementalAfterRingWrap(t *testing.T) {
	d := tracerTestWindow(t)
	defer d.painter.release()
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
