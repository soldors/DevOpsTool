package oracle

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/tracer"
)

// Opt in separately: this creates distinct cursors and reads shared SQL.
func TestLiveOracleVSQLCoverage(t *testing.T) {
	if os.Getenv("OPSTOOL_ORACLE_VSQL_COVERAGE") != "1" {
		t.Skip("opt in to V$SQL coverage test on a test database")
	}
	target, secrets := liveOracleIdentity(t)
	a, db := liveOracleAdapter(t, target, secrets)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	const distinct = 100
	const repeats = 3
	tag := time.Now().UnixNano()
	queries := make([]string, distinct)
	run := func() {
		for i, q := range queries {
			var one int
			if err := conn.QueryRowContext(ctx, q).Scan(&one); err != nil || one != 1 {
				t.Fatalf("probe %d: %v", i, err)
			}
		}
	}
	for i := range queries {
		padding := ""
		if i%10 == 0 {
			padding = strings.Repeat("x", 1100)
		}
		queries[i] = fmt.Sprintf("SELECT /* coverage_%d_%03d%s */ 1 FROM dual", tag, i, padding)
	}
	run() // Warm the same child cursors before establishing the baseline.
	engine := tracer.NewOracleEngine(a, target, secrets, tracer.OracleConfig{LookbackSec: 90})
	if err := engine.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer engine.Stop(context.Background())
	for i := 0; i < repeats; i++ {
		run()
	}
	ring := tracer.NewRing(0)
	for i := 0; i < 5; i++ {
		batch, err := engine.Poll(ctx)
		if err != nil {
			t.Fatal(err)
		}
		ring.Append(batch...)
		ring.FillOracleText("", engine.TakeSQLText())
		counts := map[string]int64{}
		for _, ev := range ring.Snapshot() {
			if ev.OracleSample == "增量" {
				counts[ev.SQL] += ev.Executions
			}
		}
		found, calls := 0, int64(0)
		for _, q := range queries {
			n := counts[q]
			if n > repeats {
				t.Fatalf("overcount: %d > %d", n, repeats)
			}
			if n > 0 {
				found++
			}
			calls += n
		}
		t.Logf("matched SQL %d/%d, matched executions %d/%d", found, distinct, calls, distinct*repeats)
		if found*100 >= 99*distinct && calls*100 >= 99*distinct*repeats {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatal("V$SQL coverage below 99%", engine.SQLCoverage())
}
