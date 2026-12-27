package tracer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestRingSoftByteLimitKeepsNewestEvent(t *testing.T) {
	r := NewRingWithLimits(100, 1024)
	e := func(id string, n int) TraceEvent { return TraceEvent{ID: id, SQL: strings.Repeat("x", n)} }
	r.Append(e("1", 400))
	r.Append(e("2", 400))
	r.Append(e("3", 400))
	snap := r.Snapshot()
	if len(snap) != 2 || snap[0].ID != "2" || snap[1].ID != "3" {
		t.Fatalf("oldest not evicted by bytes: %+v", snap)
	}
	if r.SQLBytes() != 800 || r.EvictedByBytes() != 1 {
		t.Fatalf("sqlBytes=%d evicted=%d", r.SQLBytes(), r.EvictedByBytes())
	}
	r.Append(e("4", 400))
	if r.SQLBytes() > 1024 || r.EvictedByBytes() != 2 || r.Snapshot()[0].ID != "3" {
		t.Fatalf("after more append sqlBytes=%d evicted=%d snap=%+v", r.SQLBytes(), r.EvictedByBytes(), r.Snapshot())
	}
	big := NewRingWithLimits(100, 1024)
	big.Append(e("huge", 2048))
	if got := big.Snapshot(); len(got) != 1 || got[0].ID != "huge" || big.SQLBytes() != 2048 {
		t.Fatalf("oversized newest event not retained: %+v bytes=%d", got, big.SQLBytes())
	}
	big.Clear()
	if big.SQLBytes() != 0 || big.EvictedByBytes() != 0 || big.Len() != 0 {
		t.Fatal("Clear did not reset byte accounting")
	}
	fill := NewRingWithLimits(10, 1024)
	fill.Append(TraceEvent{ID: "p/1", SQLID: "s1"}, TraceEvent{ID: "p/2", SQLID: "s2"})
	if fill.SQLBytes() != 0 {
		t.Fatal("empty sql bytes nonzero")
	}
	fill.FillOracleText("p/", map[string]string{"s1": strings.Repeat("a", 400)})
	if fill.SQLBytes() != 400 {
		t.Fatalf("FillOracleText bytes=%d want400", fill.SQLBytes())
	}
}

func TestTransactionProbeNoiseMSSQLAndCollapseValues(t *testing.T) {
	for _, sql := range []string{
		"exec sp_reset_connection",
		"EXEC sys.sp_reset_connection",
		"SET TRANSACTION ISOLATION LEVEL READ UNCOMMITTED;",
	} {
		if (FilterSpec{HideNoise: true}).Match(TraceEvent{Engine: EngineMSSQL, Kind: KindSQL, SQL: sql}) {
			t.Fatalf("HideNoise did not filter %q", sql)
		}
	}
	for _, sql := range []string{"SELECT 1", "UPDATE t SET x=1", "SET TRANSACTION ISOLATION LEVEL READ UNCOMMITTED; SELECT 1"} {
		if !(FilterSpec{HideNoise: true}).Match(TraceEvent{Engine: EngineMSSQL, Kind: KindSQL, SQL: sql}) {
			t.Fatalf("HideNoise over-filtered %q", sql)
		}
	}
	if got := Normalize("insert into t values (?, ?), (?, ?), (?, ?)"); got != "insert into t values (?, ?)" {
		t.Fatalf("values collapse=%q", got)
	}
	if got := Normalize("insert into t values (1, 2), (3, 4), (5, 6)"); got != "insert into t values (?, ?)" {
		t.Fatalf("values collapse numeric=%q", got)
	}
	if got := Normalize("insert into t values (now(), ?), (nextval('x'), ?)"); strings.Count(got, "values (") != 1 {
		t.Fatalf("non-placeholder values unexpectedly collapsed: %q", got)
	}
}

type p2OracleFetchRunner struct {
	queries []string
	failGV  bool
	text    string
}

func (r *p2OracleFetchRunner) StreamQuery(_ context.Context, _ core.Target, _ core.Secrets, sql string, fn func(cols []string, row []string) error) (int, error) {
	r.queries = append(r.queries, sql)
	if r.failGV && strings.Contains(sql, "gv$sql") {
		return 0, errors.New("ORA-00942: table or view does not exist")
	}
	if strings.Contains(sql, "sql_fulltext") && r.text != "" {
		if err := fn([]string{"sql_id", "sql_fulltext"}, []string{"abc", r.text}); err != nil {
			return 0, err
		}
		return 1, nil
	}
	return 0, nil
}

func (r *p2OracleFetchRunner) Exec(context.Context, core.Target, core.Secrets, string) error {
	return nil
}

func TestOracleFetchSQLTextNowFallbackAndCache(t *testing.T) {
	text := "SELECT 中文列 FROM 表 WHERE id=1"
	r := &p2OracleFetchRunner{failGV: true, text: text}
	e := NewOracleEngine(r, core.Target{}, nil, OracleConfig{Marker: "opstool_tracer"})
	got, err := e.FetchSQLTextNow(context.Background(), "abc", 0, 1)
	if err != nil || got != text {
		t.Fatalf("fallback fetch=%q err=%v", got, err)
	}
	if !e.useV || len(r.queries) < 2 || !strings.Contains(r.queries[0], "gv$sql") || !strings.Contains(r.queries[len(r.queries)-1], "v$sql") {
		t.Fatalf("gv to v fallback queries=%v useV=%v", r.queries, e.useV)
	}
	if !strings.Contains(r.queries[0], "child_number = 0") || !strings.Contains(r.queries[0], "inst_id = 1") || !strings.Contains(r.queries[0], "opstool_tracer") {
		t.Fatalf("fetch query missing preference/marker: %s", r.queries[0])
	}
	n := len(r.queries)
	if got2, err := e.FetchSQLTextNow(context.Background(), "abc", 0, 1); err != nil || got2 != text || len(r.queries) != n {
		t.Fatalf("cache hit did not avoid query: %q err=%v queries=%d", got2, err, len(r.queries)-n)
	}
	r2 := &p2OracleFetchRunner{text: "SELECT 1"}
	e2 := NewOracleEngine(r2, core.Target{}, nil, OracleConfig{})
	if got, err := e2.FetchSQLTextNow(context.Background(), "abc", -1, 0); err != nil || got != "SELECT 1" || e2.useV {
		t.Fatalf("gv direct fetch=%q err=%v useV=%v", got, err, e2.useV)
	}
	miss := &p2OracleFetchRunner{}
	em := NewOracleEngine(miss, core.Target{}, nil, OracleConfig{})
	if _, err := em.FetchSQLTextNow(context.Background(), "abc", 0, 0); err == nil || !strings.Contains(err.Error(), "共享池") {
		t.Fatalf("missing text error=%v", err)
	}
}
