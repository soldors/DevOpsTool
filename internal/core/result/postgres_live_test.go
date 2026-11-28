//go:build live

package result_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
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

func TestC7PostgresBigIntNumericToCSV(t *testing.T) {
	if os.Getenv("OPSTOOL_PG_LIVE") != "1" {
		t.Skip("未启用回环真库（OPSTOOL_PG_LIVE != 1）")
	}
	dataDir := filepath.Join(t.TempDir(), "pgdata")
	port := 56432 + int(time.Now().UnixNano()%1000)
	pg := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Version(embeddedpostgres.V16).
		DataPath(dataDir).
		Username("postgres").
		Password("loopback-pw").
		Database("opstool_test").
		Port(uint32(port)).
		RuntimePath(filepath.Join(t.TempDir(), "pgruntime")).
		Logger(os.Stderr))
	if err := pg.Start(); err != nil {
		t.Skipf("回环 PostgreSQL 启动失败（二进制下载或端口问题）: %v", err)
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
	_, err = conn.Exec(ctx, `DROP TABLE IF EXISTS core_numeric_types;
		CREATE TABLE core_numeric_types(id bigint, amount numeric, label text);
		INSERT INTO core_numeric_types VALUES
		(9007199254740992, 0.1, 'base'),
		(9007199254740993, 0.10000000000000001, 'precise'),
		(9007199254740992, 1.00, 'same-int'),
		(NULL, NULL, 'null');`)
	if err != nil {
		t.Fatal(err)
	}
	adapter.ReadOnlySession = true

	snap, err := adapter.RunQuery(ctx, target, secrets,
		"SELECT id, amount, label FROM core_numeric_types ORDER BY label", core.PreviewRowLimit)
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{snap.Columns[0].TypeName, snap.Columns[1].TypeName, snap.Columns[2].TypeName}; !reflect.DeepEqual(got, []string{"int8", "numeric", "text"}) {
		t.Fatalf("column types = %v", got)
	}
	precise := c7RowByLabel(t, snap, "precise")
	var rawID, rawAmount string
	if err := conn.QueryRow(ctx, `SELECT id::text, amount::text FROM core_numeric_types WHERE label='precise'`).
		Scan(&rawID, &rawAmount); err != nil {
		t.Fatal(err)
	}
	if rawID != precise[0].Text || rawAmount != precise[1].Text {
		t.Fatalf("database text mapping mismatch: raw=%q,%q snapshot=%q,%q", rawID, rawAmount, precise[0].Text, precise[1].Text)
	}
	if precise[0].Text != "9007199254740993" || precise[1].Text != "0.10000000000000001" {
		t.Fatalf("precise values changed: %+v", precise)
	}

	view := result.New(snap)
	if err := view.Sort([]result.SortKey{{Column: 0}, {Column: 1, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	sortedLabels := c7Labels(view.Rows())
	if !reflect.DeepEqual(sortedLabels, []string{"null", "same-int", "base", "precise"}) {
		t.Fatalf("sorted labels = %v", sortedLabels)
	}
	if err := view.Filter([]result.Filter{{Column: 1, Op: result.OpGt, Value: "0.1"}}); err != nil {
		t.Fatal(err)
	}
	rows := view.Rows()
	filteredLabels := c7Labels(rows)
	if !reflect.DeepEqual(filteredLabels, []string{"same-int", "precise"}) {
		t.Fatalf("filtered labels = %v", filteredLabels)
	}
	order := make([]int, len(rows))
	for i, row := range rows {
		order[i] = row.Index
	}

	path := filepath.Join(t.TempDir(), "core-types.csv")
	svc := export.NewService(core.NewDispatcher())
	if _, err := svc.StartSync(ctx, export.Request{
		TargetPath: path, Snapshot: snap, Order: order, Columns: []int{2, 1, 0}, IncludeHeader: true,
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
		{"label", "amount", "id"},
		{"same-int", "1.00", "9007199254740992"},
		{"precise", "0.10000000000000001", "9007199254740993"},
	}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("CSV records = %q, want %q", records, want)
	}

	summary := fmt.Sprintf("types=%s,%s,%s\nraw_precise=%s,%s\nsorted=%v\nfiltered=%v\ncsv=%q\n",
		snap.Columns[0].TypeName, snap.Columns[1].TypeName, snap.Columns[2].TypeName,
		rawID, rawAmount, sortedLabels, filteredLabels, records)
	if evidenceDir := os.Getenv("OPSTOOL_C7_EVIDENCE_DIR"); evidenceDir != "" {
		if err := os.MkdirAll(evidenceDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(evidenceDir, "c7-loopback-summary.txt"), []byte(summary), 0o600); err != nil {
			t.Fatal(err)
		}
		encoded := base64.StdEncoding.EncodeToString(data)
		if err := os.WriteFile(filepath.Join(evidenceDir, "c7-loopback.csv.b64"), []byte(encoded+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("types=%s,%s,%s raw_precise=%s,%s csv=%q",
		snap.Columns[0].TypeName, snap.Columns[1].TypeName, snap.Columns[2].TypeName,
		rawID, rawAmount, records)
}

func c7RowByLabel(t *testing.T, snap *core.ResultSnapshot, label string) core.Row {
	t.Helper()
	for _, row := range snap.Rows {
		if row[2].Text == label {
			return row
		}
	}
	t.Fatalf("label %q not found", label)
	return nil
}

func c7Labels(rows []result.PageRow) []string {
	labels := make([]string, len(rows))
	for i, row := range rows {
		labels[i] = row.Cells[2].Text
	}
	return labels
}

func c7ReadCSV(data []byte) ([][]string, error) {
	if len(data) < 3 || data[0] != 0xEF || data[1] != 0xBB || data[2] != 0xBF {
		return nil, fmt.Errorf("missing UTF-8 BOM")
	}
	reader := csv.NewReader(bytes.NewReader(data[3:]))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	return records, nil
}
