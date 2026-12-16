package homemon

import (
	"context"
	"opstool/internal/core"
	"testing"
	"time"
)

func TestCancelRestart(t *testing.T) {
	var m Manager
	q := make(chan func(), 4)
	post := func(f func()) { q <- f }
	change := func() {}
	wait := func() func() {
		select {
		case f := <-q:
			return f
		case <-time.After(time.Second):
			t.Fatal("no callback")
			return nil
		}
	}
	m.Start(func(context.Context) Snapshot { return Snapshot{Sessions: 9} }, post, change)
	stale := wait()
	m.Reset()
	started := make(chan struct{})
	stopped := make(chan struct{})
	m.Start(func(ctx context.Context) Snapshot { close(started); <-ctx.Done(); close(stopped); return Snapshot{} }, post, change)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	stale()
	if len(m.History) != 0 {
		t.Fatal("stale sample")
	}
	m.Stop()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("not canceled")
	}
	sample := func(context.Context) Snapshot { return Snapshot{Sessions: 2} }
	m.Start(sample, post, change)
	m.Start(sample, post, change)
	wait()()
	m.Stop()
	m.Paused = true
	m.Start(sample, post, change)
	if m.Running() || len(m.History) != 1 || m.History[0].Sessions != 2 {
		t.Fatal("pause")
	}
	m.Paused = false
	m.Start(sample, post, change)
	wait()()
	m.Stop()
	if len(m.History) != 2 || !m.History[1].Break {
		t.Fatal("missing gap")
	}
}
func TestRetention(t *testing.T) {
	var m Manager
	now := time.Now()
	for i := 0; i < 500; i++ {
		m.accept(Snapshot{At: now.Add(time.Duration(i) * time.Second), Programs: []Program{{Name: "a"}}})
	}
	if len(m.History) != 60 || m.History[58].Programs != nil {
		t.Fatal("unbounded")
	}
	m.accept(Snapshot{At: now.Add(time.Hour)})
	if len(m.History) != 1 {
		t.Fatal("expired history")
	}
}
func TestDatabase(t *testing.T) {
	for _, driver := range []core.Driver{core.DriverMSSQL, core.DriverOracle, core.DriverPostgres, core.DriverMySQL} {
		src := Database(core.Target{Driver: driver}, func(_ context.Context, _ core.Target, q string, fn func([]string, []string) error) error {
			if q == "" {
				t.Fatal("empty query")
			}
			return fn(nil, []string{"app", "host", "3", "2", "1", "1234", "100", "20", "4", "52"})
		})
		v := src(context.Background())
		if v.Values[0] != 100 || v.Values[2] != 4 || v.Programs[0].Seconds != 1.234 {
			t.Fatal(v)
		}
	}
}
func TestWindowsSample(t *testing.T) {
	s := Local()(context.Background())
	t.Log(s.Values, len(s.Programs))
	if s.Values[0] < 0 || s.Values[0] > 100 || s.Values[1] <= 0 || s.Values[2] < 0 || len(s.Programs) == 0 {
		t.Fatal("missing local readings")
	}
}
