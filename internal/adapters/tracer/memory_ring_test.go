package tracer

import "testing"

func TestMemoryCoreRing(t *testing.T) {
	r := NewRing(3)
	for _, x := range []string{"1", "2", "3", "4"} {
		r.Append(TraceEvent{ID: x})
	}
	snapshot := r.Snapshot()
	if snapshot[0].ID != "2" || snapshot[2].ID != "4" {
		t.Fatal(snapshot)
	}
	r.Append(TraceEvent{ID: "5"}, TraceEvent{ID: "6"})
	if x := r.Snapshot(); x[0].ID != "4" || x[2].ID != "6" || snapshot[0].ID != "2" {
		t.Fatal(x)
	}
	r.Append(TraceEvent{ID: "7"}, TraceEvent{ID: "8"}, TraceEvent{ID: "9"}, TraceEvent{ID: "10"})
	if x := r.Snapshot(); x[0].ID != "8" || x[2].ID != "10" || r.Total() != 10 {
		t.Fatal(x)
	}
	if n := testing.AllocsPerRun(100, func() { r.Append(TraceEvent{ID: "last"}) }); n != 0 {
		t.Fatal(n)
	}
	old := r.items
	r.Clear()
	for _, ev := range old {
		if ev.ID != "" {
			t.Fatal("retained event")
		}
	}
	if r.Len() != 0 || r.Total() != 0 {
		t.Fatal("clear")
	}
}
