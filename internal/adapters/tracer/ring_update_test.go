package tracer

import "testing"

func TestRingUpdateByID(t *testing.T) {
	r := NewRing(3)
	r.Append(TraceEvent{ID: "a", RowCount: 0, DurationMS: 1}, TraceEvent{ID: "b", SQL: "select 1"})
	ok := r.UpdateByID("a", func(ev *TraceEvent) {
		ev.RowCount = 12
		ev.DurationMS += 4.5
		ev.Slow = true
	})
	if !ok {
		t.Fatal("existing ID not found")
	}
	snap := r.Snapshot()
	if snap[0].RowCount != 12 || snap[0].DurationMS != 5.5 || !snap[0].Slow || snap[1].ID != "b" {
		t.Fatalf("update mismatch: %+v", snap)
	}
	if r.UpdateByID("missing", func(*TraceEvent) { t.Fatal("must not run") }) {
		t.Fatal("missing ID reported updated")
	}
	if r.UpdateByID("", func(*TraceEvent) { t.Fatal("must not run") }) {
		t.Fatal("empty ID reported updated")
	}
	if r.Total() != 2 || r.Len() != 2 {
		t.Fatalf("update changed ring accounting: total=%d len=%d", r.Total(), r.Len())
	}
}
