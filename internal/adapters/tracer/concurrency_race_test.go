package tracer

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestConcurrentRingReadWriteAndStats(t *testing.T) {
	const writers, readers, iters = 4, 4, 600
	r := NewRingWithLimits(64, 64<<10)
	done := make(chan struct{})
	var rw sync.WaitGroup
	for i := 0; i < readers; i++ {
		rw.Add(1)
		go func() {
			defer rw.Done()
			for {
				select {
				case <-done:
					return
				default:
					_ = r.Snapshot()
					_ = r.AppendSnapshot(nil)
					_, _, _ = r.AppendSince(0, nil)
					_ = r.SQLBytes()
					_ = r.Len()
					_ = r.Total()
					_ = r.EvictedByBytes()
				}
			}
		}()
	}
	var wg sync.WaitGroup
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				ev := TraceEvent{ID: fmt.Sprintf("%d-%d", w, i), SQLID: fmt.Sprintf("s%d", i%16),
					SQL: strings.Repeat("x", 32+i%64), DurationMS: float64(i % 90)}
				r.Append(ev)
				if i%17 == 0 {
					_ = r.UpdateByID(ev.ID, func(e *TraceEvent) { e.RowCount = int64(i) })
				}
				if i%29 == 0 {
					r.FillOracleText("p/", map[string]string{ev.SQLID: "SELECT filled"})
				}
			}
		}(w)
	}
	wg.Wait()
	close(done)
	rw.Wait()
	if r.Len() > 64 || r.SQLBytes() > 64<<10 {
		t.Fatalf("invariants broken: len=%d sqlBytes=%d", r.Len(), r.SQLBytes())
	}
	if r.Total() != writers*iters {
		t.Fatalf("total=%d want %d", r.Total(), writers*iters)
	}
	_ = r.Snapshot()
}

func TestConcurrentMSSQLDedupExactlyOnce(t *testing.T) {
	e := NewMSSQLEngine(nil, core.Target{}, nil, MSSQLConfig{AppName: "OpsTool"})
	const eventsN, workers = 512, 16
	template := make([]TraceEvent, eventsN)
	for i := range template {
		template[i] = TraceEvent{Engine: EngineMSSQL, Kind: KindSQL, SPID: 7,
			Raw: map[string]string{"event_sequence": strconv.Itoa(i)}, SQL: "select 1"}
	}
	out := make(chan []TraceEvent, workers)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := append([]TraceEvent(nil), template...)
			out <- e.dedup(local)
			_ = e.Mode()
			_ = e.Notice()
		}()
	}
	wg.Wait()
	close(out)
	seenID := map[string]bool{}
	total := 0
	for got := range out {
		total += len(got)
		for _, ev := range got {
			if ev.ID == "" || seenID[ev.ID] {
				t.Fatalf("duplicate/empty ID %q", ev.ID)
			}
			seenID[ev.ID] = true
		}
	}
	if total != eventsN {
		t.Fatalf("dedup accepted %d across concurrent callers, want %d", total, eventsN)
	}
}

type concurrentQueryRunner struct {
	cols []string
	rows [][]string
}

func (r *concurrentQueryRunner) StreamQuery(_ context.Context, _ core.Target, _ core.Secrets, _ string, fn func(cols []string, row []string) error) (int, error) {
	for _, row := range r.rows {
		if err := fn(r.cols, row); err != nil {
			return 0, err
		}
	}
	return len(r.rows), nil
}

func TestConcurrentMySQLPollDedupSingleWinner(t *testing.T) {
	runner := &concurrentQueryRunner{
		cols: []string{"ID", "USER", "HOST", "DB", "COMMAND", "TIME", "STATE", "INFO"},
		rows: [][]string{
			{"101", "app", "h:1", "shop", "Query", "1.5", "executing", "SELECT 1"},
			{"102", "app", "h:1", "shop", "Query", "0.5", "executing", "SELECT 2"},
		},
	}
	e := NewMySQLEngine(runner, core.Target{}, core.Secrets{}, MySQLConfig{})
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	const workers = 8
	out := make(chan int, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			evs, err := e.Poll(context.Background())
			if err != nil {
				t.Errorf("poll: %v", err)
			}
			out <- len(evs)
		}()
	}
	wg.Wait()
	close(out)
	total := 0
	for n := range out {
		total += n
	}
	if total != 2 {
		t.Fatalf("concurrent Poll accepted %d rows, want each once (2)", total)
	}
	_ = e.Stop(context.Background())
}

type concurrentOracleRunner struct{}

func (r *concurrentOracleRunner) StreamQuery(_ context.Context, _ core.Target, _ core.Secrets, sql string, fn func(cols []string, row []string) error) (int, error) {
	if strings.Contains(sql, "sql_fulltext") {
		if err := fn([]string{"sql_id", "sql_fulltext"}, []string{"abc", "SELECT 1 FROM dual"}); err != nil {
			return 0, err
		}
		return 1, nil
	}
	return 0, nil
}
func (r *concurrentOracleRunner) Exec(context.Context, core.Target, core.Secrets, string) error {
	return nil
}

func TestConcurrentOracleCoverageProcessAndFetchSQLTextNow(t *testing.T) {
	for round := 0; round < 20; round++ {
		run := newSQLCoverageRun()
		e := NewOracleEngine(&concurrentOracleRunner{}, core.Target{}, core.Secrets{}, OracleConfig{Marker: "m"})
		e.sqlRun = run
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				evs := []TraceEvent{{Engine: EngineOracle, SQLID: "abc", OracleSample: "增量", Executions: 1}}
				run.process(context.Background(), e, false, evs, time.Now(), 1, false, 60)
			}()
		}
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, _ = e.FetchSQLTextNow(context.Background(), "abc", 0, 0)
			}()
		}
		close(start)
		wg.Wait()
		_ = e.SQLCoverage()
		_ = e.TakeSQLText()
	}
}

func BenchmarkRingAppendSteady(b *testing.B) {
	r := NewRingWithLimits(DefaultRingCapacity, DefaultRingMaxBytes)
	ev := TraceEvent{ID: "steady", Engine: EngineMSSQL, Kind: KindSQL, SQL: "SELECT * FROM orders WHERE id = 1"}
	for i := 0; i < DefaultRingCapacity; i++ {
		r.Append(ev)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Append(ev)
	}
}

func BenchmarkRingSnapshot10K(b *testing.B) {
	r := NewRingWithLimits(DefaultRingCapacity, DefaultRingMaxBytes)
	ev := TraceEvent{Engine: EngineMSSQL, Kind: KindSQL, SQL: "SELECT 1"}
	for i := 0; i < DefaultRingCapacity; i++ {
		r.Append(ev)
	}
	dst := make([]TraceEvent, 0, DefaultRingCapacity)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dst = r.AppendSnapshot(dst[:0])
	}
	if len(dst) != DefaultRingCapacity {
		b.Fatal(len(dst))
	}
}

func BenchmarkMSSQLDedupDuplicateSteady(b *testing.B) {
	e := NewMSSQLEngine(nil, core.Target{}, nil, MSSQLConfig{AppName: "OpsTool"})
	evs := make([]TraceEvent, 256)
	for i := range evs {
		evs[i] = TraceEvent{Engine: EngineMSSQL, Kind: KindSQL, SPID: 1, Raw: map[string]string{"event_sequence": strconv.Itoa(i)}}
	}
	e.dedup(evs)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = e.dedup(evs)
	}
}

func TestRingByteLimitEvictionOrderAndAppendSince(t *testing.T) {
	ev := func(id string, n int) TraceEvent {
		return TraceEvent{ID: id, SQL: strings.Repeat("x", n)}
	}
	r := NewRingWithLimits(1000, 1024)

	r.Append(ev("1", 400), ev("2", 400))
	if r.Len() != 2 || r.SQLBytes() != 800 || r.EvictedByBytes() != 0 {
		t.Fatalf("after first batch: len=%d sql=%d evicted=%d", r.Len(), r.SQLBytes(), r.EvictedByBytes())
	}
	out, total, reset := r.AppendSince(1, nil)
	if reset || total != 2 || len(out) != 1 || out[0].ID != "2" {
		t.Fatalf("AppendSince below limit: out=%+v total=%d reset=%v", out, total, reset)
	}

	r.Append(ev("3", 400)) // 1200 > 1024 → byte trim evicts "1", leaves [2,3]
	snap := r.Snapshot()
	if len(snap) != 2 || snap[0].ID != "2" || snap[1].ID != "3" || r.SQLBytes() != 800 {
		t.Fatalf("after evict 1: snap=%+v sql=%d", snap, r.SQLBytes())
	}
	out, total, reset = r.AppendSince(1, nil)
	if reset || total != 3 || len(out) != 2 || out[0].ID != "2" || out[1].ID != "3" {
		t.Fatalf("AppendSince still within retained window: out=%+v total=%d reset=%v", out, total, reset)
	}

	r.Append(ev("4", 400)) // evicts "2", leaves [3,4]
	if _, _, reset := r.AppendSince(1, nil); !reset {
		t.Fatal("AppendSince must reset after byte eviction of an unseen event")
	}

	// More appends than slots: start must wrap the physical slot array many
	// times while logical FIFO order remains consecutive.
	for i := 5; i <= 1200; i++ {
		r.Append(ev(strconv.Itoa(i), 400))
	}
	snap = r.Snapshot()
	if len(snap) != 2 || snap[0].ID != "1199" || snap[1].ID != "1200" {
		t.Fatalf("after wrap: snap ids=%q,%q", snap[0].ID, snap[1].ID)
	}
	var sum uint64
	for _, x := range snap {
		sum += uint64(len(x.SQL))
	}
	if sum != r.SQLBytes() || sum != 800 || r.SQLBytes() > 1024 {
		t.Fatalf("sqlBytes mismatch: computed=%d reported=%d max=%d", sum, r.SQLBytes(), 1024)
	}
	if r.Len() != 2 || r.Total() != 1200 || r.EvictedByBytes() != 1198 {
		t.Fatalf("accounting after wrap: len=%d total=%d evicted=%d", r.Len(), r.Total(), r.EvictedByBytes())
	}
	// At the edge: the last two are still addressable, the one before was evicted.
	out, total, reset = r.AppendSince(1200-2, nil)
	if reset || total != 1200 || len(out) != 2 || out[0].ID != "1199" || out[1].ID != "1200" {
		t.Fatalf("AppendSince boundary retained: out=%+v total=%d reset=%v", out, total, reset)
	}
	if _, _, reset := r.AppendSince(1200-3, nil); !reset {
		t.Fatal("AppendSince boundary evicted must reset")
	}

	// A single event larger than maxBytes must still retain the newest one.
	big := NewRingWithLimits(1000, 1024)
	big.Append(ev("huge", 2048))
	got := big.Snapshot()
	if len(got) != 1 || got[0].ID != "huge" || big.SQLBytes() != 2048 || big.Len() != 1 {
		t.Fatalf("oversized newest event: got=%+v sql=%d len=%d", got, big.SQLBytes(), big.Len())
	}
}

func TestRingAppendByteLimitSteadyZeroAllocs(t *testing.T) {
	r := NewRingWithLimits(1000, 1024)
	ev := TraceEvent{ID: "steady", SQL: strings.Repeat("x", 128)}
	for i := 0; i < 200; i++ {
		r.Append(ev)
	}
	if r.SQLBytes() == 0 || r.SQLBytes() > 1024 || r.EvictedByBytes() == 0 {
		t.Fatalf("precondition: sql=%d evicted=%d", r.SQLBytes(), r.EvictedByBytes())
	}
	if got := testing.AllocsPerRun(500, func() { r.Append(ev) }); got != 0 {
		t.Fatalf("steady byte-limit Append allocs=%v want 0", got)
	}
}

func BenchmarkRingAppendByteLimitSteady(b *testing.B) {
	r := NewRingWithLimits(DefaultRingCapacity, 4<<20)
	ev := TraceEvent{ID: "steady", SQL: strings.Repeat("SELECT order_id, customer_name FROM orders WHERE status='pending' /* longrun */ ", 32)}
	for i := 0; i < 3000; i++ {
		r.Append(ev)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Append(ev)
	}
}
