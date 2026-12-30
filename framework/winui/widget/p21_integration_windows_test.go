package widget

import (
	"context"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/soldors/winui/host"
)

type sliceLog []string

func (s sliceLog) Len() int          { return len(s) }
func (s sliceLog) At(i int) LogEntry { return LogEntry{Text: s[i]} }
func TestP21MixedBudgetAndPrefix(t *testing.T) {
	b := NewBoundedLogSource(BoundedLogConfig{MaxBytes: 6})
	b.AppendChunk([]byte("1234"))
	b.AppendLine("xyz")
	if s := b.Stats(); s.Bytes+int64(s.PendingBytes) > 6 {
		t.Errorf("mixed writes exceeded budget: %+v", s)
	}
	for i := 0; i <= len("ab中x"); i++ {
		b := NewBoundedLogSource(BoundedLogConfig{MaxLineBytes: 4})
		data := []byte("ab中x")
		b.AppendChunk(data[:i])
		b.AppendChunk(data[i:])
		b.Flush()
		if b.At(0).Text != "ab" || b.Stats().DroppedBytes != 4 {
			t.Errorf("split %d corrupted prefix: %q %+v", i, b.At(0).Text, b.Stats())
		}
	}
}
func TestP21SelectionSourceIsolation(t *testing.T) {
	a := NewBoundedLogSource(BoundedLogConfig{})
	b := NewBoundedLogSource(BoundedLogConfig{})
	for _, s := range []string{"first", "second", "third"} {
		a.AppendLine(s)
		b.AppendLine("other")
	}
	var v TextView
	v.SetSource(nil, a)
	v.SetSelection(2, 0)
	if s, trunc := v.SelectedTextBounded(a, math.MaxInt64); trunc || s != "first\nsecond\nthird" || v.Anchor != 2 {
		t.Errorf("reverse anchor=%d text=%q truncated=%v", v.Anchor, s, trunc)
	}
	v.SetSource(nil, b)
	if s, _ := v.SelectedTextBounded(b, 100); s != "" {
		t.Fatalf("stale selection copied replacement data: %s", s)
	}
}
func TestP21SliceLogSource(t *testing.T) {
	src := sliceLog{"hi", "world"}
	var v TextView
	v.SetSearch(nil, src, "hi", true)
	for v.StepSearchBatch(src) {
	}
	if len(v.SearchMatches()) != 1 {
		t.Fatal("lost matches")
	}
	v.SetSource(nil, sliceLog{"new", "rows"})
	if v.SearchStats().CachedMatches != 0 {
		t.Fatal("stale matches")
	}
}

func TestP21DenseIncrementalContinuation(t *testing.T) {
	b := NewBoundedLogSource(BoundedLogConfig{})
	b.AppendLine("zero")
	var v TextView
	v.SetSearch(nil, b, "x", true)
	for v.StepSearchBatch(b) {
	}
	b.AppendLine(strings.Repeat("x", 301))
	v.NotifySourceUpdated(nil, b)
	for v.StepSearchBatch(b) {
	}
	if len(v.SearchMatches()) != 301 {
		t.Fatalf("dense row: %+v", v.SearchStats())
	}
}
func TestP18LastCellCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	src := &p18CancelRows{src: &p18SlowRows{n: 1}, cancel: cancel, after: 1}
	_, _, err := writeCellRange(ctx, io.Discard, src, 0, 1, []Column{{Key: 1}}, ExportCSV, false, nil)
	if err != context.Canceled {
		t.Fatalf("last cell canceled: %v", err)
	}
}

func TestP21DenseNavigationInBothDirections(t *testing.T) {
	for _, limit := range []int{1, 3} {
		src := sliceLog{strings.Repeat("甲", 80), "甲甲"}
		var v TextView
		v.SetSearch(nil, src, "甲", false, SearchOptions{MaxMatches: limit})
		for v.StepSearchBatch(src) {
		}
		check := func(i int) {
			t.Helper()
			if m, ok := v.CurrentMatch(); !ok || m.Index != i/80 || m.StartByte != i%80*3 || v.SearchStats().CachedMatches > limit {
				t.Fatalf("limit=%d wanted match %d, got %+v", limit, i, m)
			}
		}
		for i := 0; i < 82; i++ {
			v.NextMatch(nil, src)
			check(i)
		}
		for i := 80; i >= 70; i-- {
			v.PrevMatch(nil, src)
			check(i)
		}
		for i := 71; i < 82; i++ {
			v.NextMatch(nil, src)
			check(i)
		}
	}
}

func TestP21QueueBackpressureAndReplacement(t *testing.T) {
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: "Search", Width: 400, Height: 240}, &p21BlankView{})
		if err != nil {
			return err
		}
		var v TextView
		src := sliceLog{"old", "new"}
		fl := &p21Flow{t: t, w: w, tv: &v}
		w.Post(func() {
			fl.waitFor("queue drains", func() bool { return !v.SearchStats().Searching }, func() {
				m := v.SearchMatches()
				if len(m) != 1 || m[0].Index != 1 {
					t.Errorf("lost or stale results: %+v", m)
				}
				w.Close()
			})
		})
		for w.Post(func() {}) {
		}
		v.SetSearch(w, src, "old", true)
		v.SetSearch(w, src, "new", true)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
