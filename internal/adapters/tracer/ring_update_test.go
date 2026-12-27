package tracer

import "testing"

func TestRingAppendSinceClearAndRefill(t *testing.T) {
	for _, n := range []int{2, 3} {
		r := NewRing(4)
		r.Append(TraceEvent{ID: "old-a"}, TraceEvent{ID: "old-b"})
		seen := r.Cursor()
		r.Clear()
		fresh := []TraceEvent{{ID: "a"}, {ID: "b"}, {ID: "c"}}
		r.Append(fresh[:n]...)
		dst := []TraceEvent{{ID: "prefix"}}
		out, total, reset := r.AppendSince(seen.Total, dst)
		if !reset || total != int64(n) || len(out) != 1 || out[0].ID != "prefix" {
			t.Errorf("refill %d: reset=%v total=%d dst length=%d", n, reset, total, len(out))
		}
		out, current, reset := r.AppendSinceCursor(seen, dst)
		if !reset || len(out) != 1 || current != r.Cursor() {
			t.Fatalf("refill %d: old cursor accepted or dst modified", n)
		}
		snap, cursor := r.AppendSnapshotWithCursor(nil)
		if cursor != current || len(snap) != n || cursor.Size != n || snap[0].ID != "a" {
			t.Fatalf("refill %d: invalid snapshot cursor %+v", n, cursor)
		}
		r.Append(TraceEvent{ID: "next"})
		out, next, reset := r.AppendSinceCursor(cursor, dst)
		if reset || next != r.Cursor() || len(out) != 2 || out[1].ID != "next" {
			t.Fatalf("refill %d: same-generation append failed", n)
		}
		r.Clear()
		r.Append(snap...)
		if _, _, reset := r.AppendSinceCursor(cursor, nil); !reset {
			t.Fatal("second clear must also invalidate previously refreshed cursors")
		}
	}
}

func TestRingCursorConcurrentClear(t *testing.T) {
	r := NewRing(4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 1; i <= 1000; i++ {
			r.Clear()
			ev := TraceEvent{SPID: int64(i)}
			r.Append(ev)
			r.Append(ev)
		}
	}()
	defer func() { <-done }()
	buf := make([]TraceEvent, 0, 2)
	for {
		snap, seen := r.AppendSnapshotWithCursor(buf[:0])
		if len(snap) != seen.Size || int64(len(snap)) != seen.Total {
			t.Fatalf("inconsistent snapshot: len=%d cursor=%+v", len(snap), seen)
		}
		for _, ev := range snap {
			if ev.SPID != int64(seen.generation) {
				t.Fatal("snapshot included another generation")
			}
		}
		tail, next, reset := r.AppendSinceCursor(seen, buf[:0])
		if seen.generation != next.generation && (!reset || len(tail) != 0) {
			t.Fatal("incremental read crossed a clear")
		}
		if !reset && int64(len(tail)) != next.Total-seen.Total {
			t.Fatal("inconsistent incremental cursor")
		}
		select {
		case <-done:
			return
		default:
		}
	}
}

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
