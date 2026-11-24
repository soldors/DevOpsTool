//go:build live

package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
	"opstool/internal/core/export"
	"opstool/internal/core/result"
	"opstool/internal/core/sqltext"
)

type night30Live struct {
	db      *embeddedpostgres.EmbeddedPostgres
	conn    *pgx.Conn
	ctx     context.Context
	target  core.Target
	secrets core.Secrets
}

func newNight30Live(t *testing.T) *night30Live {
	t.Helper()
	if os.Getenv("OPSTOOL_PG_LIVE") != "1" {
		t.Skip("OPSTOOL_PG_LIVE != 1")
	}
	port := 60432 + int(time.Now().UnixNano()%1000)
	db := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Version(embeddedpostgres.V16).
		DataPath(filepath.Join(t.TempDir(), "pgdata")).
		Username("postgres").Password("loopback-pw").Database("opstool_test").
		Port(uint32(port)).RuntimePath(filepath.Join(t.TempDir(), "pgruntime")).Logger(os.Stderr))
	if err := db.Start(); err != nil {
		t.Fatalf("start isolated PG16: %v", err)
	}
	t.Cleanup(func() { _ = db.Stop() })
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	t.Cleanup(cancel)
	conn, err := pgx.Connect(ctx, fmt.Sprintf("postgres://postgres:loopback-pw@127.0.0.1:%d/opstool_test?sslmode=disable", port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	if _, err := conn.Exec(ctx, `ALTER DATABASE opstool_test SET timezone TO 'UTC'`); err != nil {
		t.Fatal(err)
	}
	return &night30Live{
		db: db, conn: conn, ctx: ctx,
		target:  core.Target{Driver: core.DriverPostgres, Host: "127.0.0.1", Port: port, Database: "opstool_test", TLSMode: core.TLSDisable, ReadOnly: true},
		secrets: core.Secrets{"username": "postgres", "password": "loopback-pw"},
	}
}

func TestNight30Live(t *testing.T) {
	t.Run("C12", func(t *testing.T) { testNight30C12Preview(t, newNight30Live(t)) })
	t.Run("C13", func(t *testing.T) { testNight30C13Cancel(t, newNight30Live(t)) })
	t.Run("C14", func(t *testing.T) { testNight30C14Prepared(t, newNight30Live(t)) })
	t.Run("C15", func(t *testing.T) { testNight30C15Pipeline(t, newNight30Live(t)) })
}

func testNight30C12Preview(t *testing.T, live *night30Live) {
	adapter := New()
	adapter.ReadOnlySession = true
	cases := []struct {
		limit, queryLimit, want int
		truncated               bool
	}{
		{10, 0, 0, false}, {1, 1, 1, false}, {10, 10, 10, false},
		{10, 11, 10, true}, {0, 10001, core.PreviewRowLimit, true}, {10001, 10001, 10001, false},
	}
	for _, tc := range cases {
		query := fmt.Sprintf(`SELECT g, g::numeric AS amount, '2024-01-01T00:00:00Z'::timestamptz AS ts,
			'2024-01-01'::date AS day, '中'::text AS label FROM generate_series(1,10001) AS g LIMIT %d`, tc.queryLimit)
		snap, err := adapter.RunQuery(live.ctx, live.target, live.secrets, query, tc.limit)
		if err != nil {
			t.Fatalf("limit %d query %d: %v", tc.limit, tc.queryLimit, err)
		}
		if len(snap.Rows) != tc.want || snap.ReadRows != tc.want || snap.Truncated != tc.truncated || snap.Permission != core.PermissionReadOnly {
			t.Fatalf("limit %d query %d = rows %d read %d truncated %v permission %s", tc.limit, tc.queryLimit, len(snap.Rows), snap.ReadRows, snap.Truncated, snap.Permission)
		}
		gotTypes := make([]string, len(snap.Columns))
		for i, col := range snap.Columns {
			gotTypes[i] = col.TypeName
		}
		if want := []string{"int4", "numeric", "timestamptz", "date", "text"}; !reflect.DeepEqual(gotTypes, want) {
			t.Fatalf("types = %v, want %v", gotTypes, want)
		}
		t.Logf("limit=%d query_limit=%d rows=%d truncated=%v types=%v", tc.limit, tc.queryLimit, len(snap.Rows), snap.Truncated, gotTypes)
	}
}

func testNight30C13Cancel(t *testing.T, live *night30Live) {
	adapter := New()
	adapter.ReadOnlySession = true
	baseline := night30Activity(t, live)
	queryCtx, cancel := context.WithCancel(live.ctx)
	done := make(chan error, 1)
	go func() {
		_, err := adapter.RunQuery(queryCtx, live.target, live.secrets, "SELECT pg_sleep(10)", 10)
		done <- err
	}()
	night30WaitActivity(t, live, "SELECT pg_sleep(10)")
	cancel()
	if err := <-done; !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("canceled query = %v", err)
	}
	night30WaitActivityCount(t, live, baseline)

	timeoutCtx, timeoutCancel := context.WithTimeout(live.ctx, 150*time.Millisecond)
	defer timeoutCancel()
	if _, err := adapter.RunQuery(timeoutCtx, live.target, live.secrets, "SELECT pg_sleep(5)", 10); !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("timeout query = %v", err)
	}
	night30WaitActivityCount(t, live, baseline)
	if _, err := adapter.RunQuery(live.ctx, live.target, live.secrets, "SELECT * FROM night30_missing", 10); !core.IsKind(err, core.ErrInternal) {
		t.Fatalf("failed query = %v", err)
	}
	night30WaitActivityCount(t, live, baseline)
	snap, err := adapter.RunQuery(live.ctx, live.target, live.secrets, "SELECT 42 AS healthy", 10)
	if err != nil || len(snap.Rows) != 1 || snap.Rows[0][0].Text != "42" {
		t.Fatalf("retry = %+v, %v", snap, err)
	}
	night30WaitActivityCount(t, live, baseline)
	t.Logf("cancel=ErrCanceled timeout=ErrTimeout failure=ErrInternal retry=ok activity_baseline=%d", baseline)
}

func testNight30C14Prepared(t *testing.T, live *night30Live) {
	if _, err := live.conn.Prepare(live.ctx, "night30_prepared", "SELECT $1::bigint AS id, $2::numeric AS amount, $3::timestamptz AS ts, $4::text AS label"); err != nil {
		t.Fatal(err)
	}
	rows, err := live.conn.Query(live.ctx, "night30_prepared", int64(9007199254740993), "0.10000000000000001", "2024-01-01T00:00:00Z", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	snap, err := buildSnapshot(rows, 10, live.target, "prepared synthetic query", core.PermissionReadOnly, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	wantTypes := []string{"int8", "numeric", "timestamptz", "text"}
	gotTypes := make([]string, len(snap.Columns))
	for i, col := range snap.Columns {
		gotTypes[i] = col.TypeName
	}
	if !reflect.DeepEqual(gotTypes, wantTypes) || snap.Rows[0][0].Text != "9007199254740993" || snap.Rows[0][1].Text != "0.10000000000000001" || snap.Rows[0][2].Text != "2024-01-01T00:00:00Z" || snap.Rows[0][3].Value != nil {
		t.Fatalf("prepared snapshot = types %v row %+v", gotTypes, snap.Rows[0])
	}
	literal := `SELECT 9007199254740993::bigint AS id, 0.10000000000000001::numeric AS amount, '2024-01-01T00:00:00Z'::timestamptz AS ts, NULL::text AS label`
	adapter := New()
	adapter.ReadOnlySession = true
	normal, err := adapter.RunQuery(live.ctx, live.target, live.secrets, literal, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(normal.Rows[0], snap.Rows[0]) {
		t.Fatalf("prepared/literal row mismatch: %+v / %+v", snap.Rows[0], normal.Rows[0])
	}
	if got := sqltext.SplitAll(`SELECT $1, $2::text; SELECT $3;`); len(got) != 2 || got[0].Text != "SELECT $1, $2::text" || got[1].Text != "SELECT $3" {
		t.Fatalf("parameter tokenization = %+v", got)
	}
	t.Logf("prepared_types=%v row=%+v parameter_statements=2", gotTypes, snap.Rows[0])
}

func testNight30C15Pipeline(t *testing.T, live *night30Live) {
	if _, err := live.conn.Exec(live.ctx, `CREATE TABLE night30_pipeline(id bigint, amount numeric, ts timestamptz, label text);
		INSERT INTO night30_pipeline VALUES
		(1,0.1,'2024-01-01T00:30:00+01:00','base'),
		(2,0.10000000000000001,'2023-12-31T23:30:00Z','precise'),
		(3,1.00,'2024-01-01T07:30:00+08:00','same'),
		(4,2,'2024-01-02T00:00:00Z','later'),
		(5,NULL,NULL,'null');`); err != nil {
		t.Fatal(err)
	}
	adapter := New()
	adapter.ReadOnlySession = true
	snap, err := adapter.RunQuery(live.ctx, live.target, live.secrets, "SELECT id, amount, ts, label FROM night30_pipeline ORDER BY id", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Rows) != 3 || !snap.Truncated || snap.ReadRows != 3 {
		t.Fatalf("pipeline preview = %+v", snap)
	}
	view := result.New(snap)
	if err := view.Sort([]result.SortKey{{Column: 1, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]result.Filter{{Column: 2, Op: result.OpEq, Value: "2023-12-31T23:30:00Z"}}); err != nil {
		t.Fatal(err)
	}
	rows := view.Rows()
	order := make([]int, len(rows))
	for i, row := range rows {
		order[i] = row.Index
	}
	path := filepath.Join(t.TempDir(), "pipeline.csv")
	svc := export.NewService(core.NewDispatcher())
	if _, err := svc.StartSync(live.ctx, export.Request{TargetPath: path, Snapshot: snap, Order: order, Columns: []int{3, 1, 0, 2}, IncludeHeader: true}); err != nil {
		t.Fatal(err)
	}
	svc.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"label", "amount", "id", "ts"},
		{"same", "1.00", "3", "2023-12-31T23:30:00Z"},
		{"precise", "0.10000000000000001", "2", "2023-12-31T23:30:00Z"},
		{"base", "0.1", "1", "2023-12-31T23:30:00Z"},
	}
	if !reflect.DeepEqual(records, want) || snap.Rows[0][0].Text != "1" || snap.Rows[1][0].Text != "2" || snap.Rows[2][0].Text != "3" {
		t.Fatalf("pipeline CSV = %q, snapshot = %+v", records, snap.Rows)
	}
	summary := fmt.Sprintf("preview_rows=%d truncated=%v sorted_filtered=%v csv_sha256=%x csv_bytes=%d\ncsv=%q\n",
		len(snap.Rows), snap.Truncated, []string{"same", "precise", "base"}, sha256.Sum256(data), len(data), records)
	if evidenceDir := os.Getenv("OPSTOOL_N30_C15_EVIDENCE_DIR"); evidenceDir != "" {
		if err := os.MkdirAll(evidenceDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(evidenceDir, "c15-summary.txt"), []byte(summary), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(evidenceDir, "c15.csv.b64"), []byte(base64.StdEncoding.EncodeToString(data)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("pipeline preview=%d truncated=%v csv=%q", len(snap.Rows), snap.Truncated, records)
}

func night30Activity(t *testing.T, live *night30Live) int {
	t.Helper()
	var count int
	if err := live.conn.QueryRow(live.ctx, `SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid()`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func night30WaitActivity(t *testing.T, live *night30Live, query string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var count int
		if err := live.conn.QueryRow(live.ctx, `SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE datname=current_database() AND query=$1`, query).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count > 0 {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("query did not start: %s", query)
}

func night30WaitActivityCount(t *testing.T, live *night30Live, baseline int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if night30Activity(t, live) <= baseline {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("connections not released: baseline %d current %d", baseline, night30Activity(t, live))
}

func TestNight30C13ErrorMessagesScrubSecrets(t *testing.T) {
	secrets := core.Secrets{"username": "postgres", "password": "loopback-pw"}
	err := classify(fmt.Errorf("password loopback-pw failed for postgres"), "postgres.test", secrets)
	if err == nil || strings.Contains(err.Error(), "loopback-pw") || strings.Contains(err.Error(), "postgres") {
		t.Fatalf("secret scrub failed: %v", err)
	}
}
