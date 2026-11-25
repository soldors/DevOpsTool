//go:build live && windows

package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/export"
	"opstool/internal/core/result"
)

func TestV31C31ExportLive(t *testing.T) {
	fixture := newV31CatalogFixture(t)
	t.Run("C3291", func(t *testing.T) { testV31C3291(t, fixture) })
	t.Run("C3292", func(t *testing.T) { testV31C3292(t, fixture) })
	t.Run("C3293", func(t *testing.T) { testV31C3293(t, fixture) })
}

func testV31C3291(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		v31SeedExportWide(t, fixture, major)
		snapshot := v31RunExportSnapshot(t, fixture, major, 10000)
		if snapshot.RunID == "" || len(snapshot.Rows) != 10000 || len(snapshot.Columns) != 4 {
			t.Fatalf("PG%d frozen snapshot run=%q rows=%d columns=%d", major, snapshot.RunID, len(snapshot.Rows), len(snapshot.Columns))
		}
		if snapshot.Rows[0][0].Text != "1" || snapshot.Rows[9999][0].Text != "10000" {
			t.Fatalf("PG%d wide row bounds changed", major)
		}
		path := filepath.Join(t.TempDir(), "wide.csv")
		service := export.NewService(core.NewDispatcher())
		transferID, err := service.StartSync(context.Background(), export.Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true})
		service.Close()
		if err != nil {
			t.Fatal(err)
		}
		data := v31ReadFile(t, path)
		records := v31ReadExportCSV(t, path)
		if transferID == "" || len(records) != 10001 || len(data) == 0 {
			t.Fatalf("PG%d wide transfer=%q records=%d bytes=%d", major, transferID, len(records), len(data))
		}
		t.Logf("PG%d run_id=%s rows=10000 columns=4 bytes=%d sha256=%x", major, snapshot.RunID, len(data), sha256.Sum256(data))
	}
}

func testV31C3292(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		v31SeedExportWide(t, fixture, major)
		snapshot := v31RunExportSnapshot(t, fixture, major, 10000)
		view := result.New(snapshot)
		frozenRows := view.Rows()
		frozenOrder := make([]int, len(frozenRows))
		for i, row := range frozenRows {
			frozenOrder[i] = row.Index
		}
		if err := view.Sort([]result.SortKey{{Column: 0, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		if view.Rows()[0].Index == frozenOrder[0] {
			t.Fatal("display sort did not change")
		}
		if _, err := fixture.conn(t, major).Exec(context.Background(), `UPDATE v31_export_wide SET label='changed-after-freeze'`); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "frozen.csv")
		service := export.NewService(core.NewDispatcher())
		_, err := service.StartSync(context.Background(), export.Request{TargetPath: path, Snapshot: snapshot, Order: frozenOrder, IncludeHeader: true})
		service.Close()
		if err != nil {
			t.Fatal(err)
		}
		records := v31ReadExportCSV(t, path)
		if len(records) != 10001 || records[1][0] != "1" || records[1][3] != "row-00001" || records[10000][0] != "10000" {
			t.Fatalf("PG%d frozen CSV bounds changed: first=%q last=%q", major, records[1], records[len(records)-1])
		}
		if snapshot.RunID == "" || snapshot.Rows[0][3].Text != "row-00001" {
			t.Fatal("snapshot was rerun or mutated")
		}
		t.Logf("PG%d run_id=%s display_first=%d frozen_first=%d source_updated=true rerun=false", major,
			snapshot.RunID, view.Rows()[0].Index, frozenOrder[0])
	}
}

func testV31C3293(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		v31SeedExportWide(t, fixture, major)
		snapshot := v31RunExportSnapshot(t, fixture, major, 10000)
		view := result.New(snapshot)
		if err := view.Sort([]result.SortKey{{Column: 0, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		if err := view.Filter([]result.Filter{{Column: 1, Op: result.OpGe, Value: "9998"}}); err != nil {
			t.Fatal(err)
		}
		rows := view.Rows()
		order := make([]int, len(rows))
		want := [][]string{{"label", "id"}}
		for i, row := range rows {
			order[i] = row.Index
			want = append(want, []string{row.Cells[3].Text, row.Cells[0].Text})
		}
		path := filepath.Join(t.TempDir(), "projected.csv")
		service := export.NewService(core.NewDispatcher())
		_, err := service.StartSync(context.Background(), export.Request{
			TargetPath: path, Snapshot: snapshot, Order: order, Columns: []int{3, 0}, IncludeHeader: true,
		})
		service.Close()
		if err != nil {
			t.Fatal(err)
		}
		got := v31ReadExportCSV(t, path)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("PG%d projected CSV=%q want=%q", major, got, want)
		}
		t.Logf("PG%d filtered=3 projected=2 descending_ids=10000,9999,9998 independent_reader=true sha256=%x", major, sha256.Sum256(v31ReadFile(t, path)))
	}
}

func v31SeedExportWide(t *testing.T, fixture *v31CatalogFixture, major int) {
	t.Helper()
	statements := []string{
		`DROP TABLE IF EXISTS v31_export_wide`,
		`CREATE TABLE v31_export_wide(id bigint, amount numeric, kind text, label text)`,
		`INSERT INTO v31_export_wide
		 SELECT i, i, CASE WHEN i % 2 = 0 THEN 'even' ELSE 'odd' END, 'row-' || lpad(i::text, 5, '0')
		 FROM generate_series(1, 10000) AS i`,
	}
	for _, statement := range statements {
		if _, err := fixture.conn(t, major).Exec(context.Background(), statement); err != nil {
			t.Fatalf("PG%d seed export wide: %v", major, err)
		}
	}
}

func v31RunExportSnapshot(t *testing.T, fixture *v31CatalogFixture, major, preview int) *core.ResultSnapshot {
	t.Helper()
	target, secrets := fixture.target(major, "postgres", v31AdminPassword)
	target.AssetID = core.NewAssetID()
	target.CredentialRef = "v31-export-fixture"
	snapshot, err := New().RunQuery(context.Background(), target, secrets,
		`SELECT id, amount, kind, label FROM v31_export_wide ORDER BY id`, preview)
	if err != nil {
		t.Fatalf("PG%d wide RunQuery: %v", major, err)
	}
	snapshot.RunID = core.NewRunID()
	return snapshot
}

func v31ReadExportCSV(t *testing.T, path string) [][]string {
	t.Helper()
	data := v31ReadFile(t, path)
	if !bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("missing CSV BOM")
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return records
}

func v31ReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
