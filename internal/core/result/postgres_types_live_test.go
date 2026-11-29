//go:build live

package result_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"

	postgresadapter "opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/export"
	result "opstool/internal/core/result"
)

func TestDay27C9PostgresTypesToViewCSV(t *testing.T) {
	if os.Getenv("OPSTOOL_PG_LIVE") != "1" {
		t.Skip("未启用回环真库（OPSTOOL_PG_LIVE != 1）")
	}
	port := 59432 + int(time.Now().UnixNano()%1000)
	pg := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Version(embeddedpostgres.V16).
		DataPath(filepath.Join(t.TempDir(), "pgdata")).
		Username("postgres").
		Password("loopback-pw").
		Database("opstool_test").
		Port(uint32(port)).
		RuntimePath(filepath.Join(t.TempDir(), "pgruntime")).
		Logger(os.Stderr))
	if err := pg.Start(); err != nil {
		t.Fatalf("回环 PostgreSQL 启动失败: %v", err)
	}
	t.Cleanup(func() { _ = pg.Stop() })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	target := core.Target{
		Driver: core.DriverPostgres, Host: "127.0.0.1", Port: port,
		Database: "opstool_test", TLSMode: core.TLSDisable, ReadOnly: true,
	}
	secrets := core.Secrets{"username": "postgres", "password": "loopback-pw"}
	adapter := postgresadapter.New()
	adminTarget := target
	adminTarget.ReadOnly = false
	pool, err := adapter.OpenPool(ctx, adminTarget, secrets)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	conn, err := pool.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	_, err = conn.Exec(ctx, `ALTER DATABASE opstool_test SET timezone TO 'UTC';
		DROP TABLE IF EXISTS core_time_types;
		CREATE TABLE core_time_types(
			id bigint, amount numeric, ts timestamptz, local_ts timestamp, day date, label text);
		INSERT INTO core_time_types VALUES
		(1, 0.1, '2024-01-01T00:30:00+01:00', '2024-01-01 00:00:00.1', '2024-01-01', 'base'),
		(2, 0.10000000000000001, '2023-12-31T23:30:00Z', '2024-01-01 00:00:00.100000000', '2024-01-01', 'precise'),
		(3, 1.00, '2024-01-01T07:30:00+08:00', '2024-01-01 00:00:00.1', '2024-01-01', 'same'),
		(4, NULL, NULL, NULL, NULL, 'null');`)
	if err != nil {
		t.Fatal(err)
	}
	adapter.ReadOnlySession = true

	snapshot, err := adapter.RunQuery(ctx, target, secrets,
		"SELECT id, amount, ts, local_ts, day, label FROM core_time_types ORDER BY id", core.PreviewRowLimit)
	if err != nil {
		t.Fatal(err)
	}
	gotTypes := make([]string, len(snapshot.Columns))
	for i, column := range snapshot.Columns {
		gotTypes[i] = column.TypeName
	}
	wantTypes := []string{"int8", "numeric", "timestamptz", "timestamp", "date", "text"}
	if !reflect.DeepEqual(gotTypes, wantTypes) {
		t.Fatalf("column types = %v, want %v", gotTypes, wantTypes)
	}
	precise := c9RowByLabel(t, snapshot, "precise")
	if _, err := conn.Exec(ctx, `SET TIME ZONE 'UTC'`); err != nil {
		t.Fatal(err)
	}
	var rawID, rawAmount, rawTS, rawLocalTS, rawDay string
	if err := conn.QueryRow(ctx, `SELECT id::text, amount::text, ts::text,
		to_char(local_ts, 'YYYY-MM-DD HH24:MI:SS.US'), day::text
		FROM core_time_types WHERE label='precise'`).
		Scan(&rawID, &rawAmount, &rawTS, &rawLocalTS, &rawDay); err != nil {
		t.Fatal(err)
	}
	gotText := []string{precise[0].Text, precise[1].Text, precise[2].Text, precise[3].Text, precise[4].Text}
	rawTime, err := time.Parse("2006-01-02 15:04:05.999999999Z07", rawTS)
	if err != nil {
		t.Fatalf("UTC timestamptz text %q: %v", rawTS, err)
	}
	wantTimestamp := rawTime.UTC().Format(time.RFC3339Nano)
	wantText := []string{rawID, rawAmount, wantTimestamp, "2024-01-01 00:00:00.1", "2024-01-01 00:00:00"}
	if !reflect.DeepEqual(gotText, wantText) {
		t.Errorf("database/snapshot text mismatch: database time=%q want=%q snapshot=%q", rawTS, wantText, gotText)
	}
	if rawDay != "2024-01-01" || precise[5].Text != "precise" {
		t.Fatalf("date/label mapping = %q/%q", rawDay, precise[5].Text)
	}
	nullRow := c9RowByLabel(t, snapshot, "null")
	for i := 1; i < 5; i++ {
		if nullRow[i].Value != nil || nullRow[i].Text != "" {
			t.Fatalf("NULL mapping changed at column %d: %+v", i, nullRow[i])
		}
	}

	view := result.New(snapshot)
	if err := view.Sort([]result.SortKey{{Column: 2}, {Column: 1, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	sortedLabels := c9Labels(view.Rows())
	if got, want := sortedLabels, []string{"null", "same", "precise", "base"}; !reflect.DeepEqual(got, want) {
		t.Errorf("time/numeric sort = %v, want %v", got, want)
	}
	if err := view.Filter([]result.Filter{{Column: 2, Op: result.OpEq, Value: "2023-12-31T23:30:00Z"}}); err != nil {
		t.Fatal(err)
	}
	rows := view.Rows()
	if got, want := c9Labels(rows), []string{"same", "precise", "base"}; !reflect.DeepEqual(got, want) {
		t.Errorf("time equality filter = %v, want %v", got, want)
	}
	for _, sameInstant := range []string{"2024-01-01T00:30:00+01:00", "2024-01-01T07:30:00+08:00"} {
		offsetView := result.New(snapshot)
		if err := offsetView.Filter([]result.Filter{{Column: 2, Op: result.OpEq, Value: sameInstant}}); err != nil {
			t.Fatal(err)
		}
		if got, want := c9Labels(offsetView.Rows()), []string{"base", "precise", "same"}; !reflect.DeepEqual(got, want) {
			t.Errorf("time equality filter %s = %v, want %v", sameInstant, got, want)
		}
	}
	order := make([]int, len(rows))
	for i, row := range rows {
		order[i] = row.Index
	}
	path := filepath.Join(t.TempDir(), "core-types.csv")
	svc := export.NewService(core.NewDispatcher())
	if _, err := svc.StartSync(ctx, export.Request{
		TargetPath: path, Snapshot: snapshot, Order: order,
		Columns: []int{5, 1, 0, 2, 3, 4}, IncludeHeader: true,
	}); err != nil {
		t.Fatal(err)
	}
	svc.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := c7ReadCSV(data)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"label", "amount", "id", "ts", "local_ts", "day"},
		{"same", "1.00", "3", wantTimestamp, "2024-01-01 00:00:00.1", "2024-01-01 00:00:00"},
		{"precise", "0.10000000000000001", "2", wantTimestamp, "2024-01-01 00:00:00.1", "2024-01-01 00:00:00"},
		{"base", "0.1", "1", wantTimestamp, "2024-01-01 00:00:00.1", "2024-01-01 00:00:00"},
	}
	if !reflect.DeepEqual(records, want) {
		t.Errorf("CSV records = %q, want %q", records, want)
	}

	summary := fmt.Sprintf("types=%v\nraw_precise=%q\nsnapshot_precise=%q\nsorted=%v\nfiltered=%v\ncsv=%q\n",
		gotTypes, []string{rawID, rawAmount, rawTS, rawLocalTS, rawDay}, gotText, sortedLabels, c9Labels(rows), records)
	if evidenceDir := os.Getenv("OPSTOOL_C9_EVIDENCE_DIR"); evidenceDir != "" {
		if err := os.MkdirAll(evidenceDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(evidenceDir, "c9-loopback-summary.txt"), []byte(summary), 0o600); err != nil {
			t.Fatal(err)
		}
		encoded := base64.StdEncoding.EncodeToString(data)
		if err := os.WriteFile(filepath.Join(evidenceDir, "c9-loopback.csv.b64"), []byte(encoded+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("types=%v raw_timestamptz=%q snapshot_timestamptz=%q filtered=%v csv=%q",
		gotTypes, rawTS, gotText[2], c9Labels(rows), records)
}

func c9RowByLabel(t *testing.T, snapshot *core.ResultSnapshot, label string) core.Row {
	t.Helper()
	for _, row := range snapshot.Rows {
		if row[5].Text == label {
			return row
		}
	}
	t.Fatalf("label %q not found", label)
	return nil
}

func c9Labels(rows []result.PageRow) []string {
	labels := make([]string, len(rows))
	for i, row := range rows {
		labels[i] = row.Cells[5].Text
	}
	return labels
}
