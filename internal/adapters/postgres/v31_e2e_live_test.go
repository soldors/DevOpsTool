//go:build live && windows

package postgres

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/export"
	"opstool/internal/core/result"
)

func TestV31C31E2ELive(t *testing.T) {
	fixture := newV31CatalogFixture(t)
	t.Run("C3321", func(t *testing.T) { testV31C3321(t, fixture) })
	t.Run("C3322", func(t *testing.T) { testV31C3322(t, fixture) })
	t.Run("C3323", func(t *testing.T) { testV31C3323(t, fixture) })
	t.Run("C3324", func(t *testing.T) { testV31C3324(t, fixture) })
	t.Run("C3325", func(t *testing.T) { testV31C3325(t, fixture) })
	t.Run("C3327", func(t *testing.T) { testV31C3327(t, fixture) })
}

func testV31C3321(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := fixture.target(major, "postgres", v31AdminPassword)
		target.AssetID = "asset-v31-synthetic"
		target.AssetName = "v31 synthetic asset"
		result, err := v31ExecRun(t, target, secrets, `SELECT current_database(), count(*) FROM v31_alpha.typical`)
		if err != nil {
			t.Fatal(err)
		}
		if result.RunID == "" || result.Snapshot.RunID != result.RunID || result.Snapshot.Target.AssetID != target.AssetID || result.Snapshot.Target.Database != v31Database {
			t.Fatalf("PG%d frozen result=%+v", major, result)
		}
		t.Logf("PG%d snapshot_id=%s asset_id=%s database=%s rows=%s target_frozen=true", major,
			result.RunID, result.Snapshot.Target.AssetID, result.Snapshot.Target.Database, result.Snapshot.Rows[0][1].Text)
	}
}

func testV31C3322(t *testing.T, fixture *v31CatalogFixture) {
	v31SeedE2E(t, fixture, 15)
	target, secrets := fixture.target(15, "postgres", v31AdminPassword)
	snapshot, err := New().RunQuery(context.Background(), target, secrets,
		`SELECT id, amount, label, happened_at FROM v31_e2e ORDER BY id`, 100)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"1", "9007199254740993", "precise", "2024-01-01T00:00:00.123456Z"},
		{"2", "0.10000000000000001", "fraction", "2024-01-02T01:02:03Z"},
		{"3", "", "null", ""},
	}
	got := v31SnapshotText(snapshot)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("PG15 e2e rows=%q want=%q", got, want)
	}
	t.Logf("PG15 rows=3 bigint_exact=true decimal_exact=true time_utc=true null_empty_distinct=true sha256=%x", sha256.Sum256([]byte(fmt.Sprint(got))))
}

func testV31C3323(t *testing.T, fixture *v31CatalogFixture) {
	var versions [][][]string
	for _, major := range []int{15, 16} {
		v31SeedE2E(t, fixture, major)
		target, secrets := fixture.target(major, "postgres", v31AdminPassword)
		snapshot, err := New().RunQuery(context.Background(), target, secrets,
			`SELECT id, amount, label, happened_at FROM v31_e2e ORDER BY id`, 100)
		if err != nil {
			t.Fatal(err)
		}
		versions = append(versions, v31SnapshotText(snapshot))
	}
	if !reflect.DeepEqual(versions[0], versions[1]) {
		t.Fatalf("PG15/PG16 output differs: %q vs %q", versions[0], versions[1])
	}
	t.Logf("PG15_PG16 rows=3 output_equal=true numeric_time_null_semantics=equal sha256=%x", sha256.Sum256([]byte(fmt.Sprint(versions[0]))))
}

func testV31C3324(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		v31SeedExportWide(t, fixture, major)
		snapshot := v31RunExportSnapshot(t, fixture, major, 10000)
		dir := t.TempDir()
		originalPath := filepath.Join(dir, "original.csv")
		filteredPath := filepath.Join(dir, "filtered.csv")
		service := export.NewService(core.NewDispatcher())
		if _, err := service.StartSync(context.Background(), export.Request{TargetPath: originalPath, Snapshot: snapshot, IncludeHeader: true}); err != nil {
			t.Fatal(err)
		}
		view := result.New(snapshot)
		if err := view.Sort([]result.SortKey{{Column: 1, Desc: true}}); err != nil {
			t.Fatal(err)
		}
		if err := view.Filter([]result.Filter{{Column: 1, Op: result.OpGe, Value: "9998"}}); err != nil {
			t.Fatal(err)
		}
		rows := view.Rows()
		order := make([]int, len(rows))
		for i, row := range rows {
			order[i] = row.Index
		}
		if _, err := service.StartSync(context.Background(), export.Request{TargetPath: filteredPath, Snapshot: snapshot, Order: order, IncludeHeader: true}); err != nil {
			t.Fatal(err)
		}
		service.Close()
		original := v31ReadExportCSV(t, originalPath)
		filtered := v31ReadExportCSV(t, filteredPath)
		originalData := v31ReadFile(t, originalPath)
		filteredData := v31ReadFile(t, filteredPath)
		if len(original) != 10001 || original[1][0] != "1" || original[10000][0] != "10000" || len(filtered) != 4 || filtered[1][0] != "10000" || filtered[3][0] != "9998" {
			t.Fatalf("PG%d export bounds original=%d filtered=%d", major, len(original), len(filtered))
		}
		if reflect.DeepEqual(originalData, filteredData) {
			t.Fatal("original and filtered exports unexpectedly equal")
		}
		t.Logf("PG%d original_rows=10000 original_sha256=%x filtered_rows=3 filtered_sha256=%x independent_reader=true", major,
			sha256.Sum256(originalData), sha256.Sum256(filteredData))
	}
}

func testV31C3325(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		if _, err := fixture.conn(t, major).Exec(context.Background(), `DROP TABLE IF EXISTS v31_truncate`); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.conn(t, major).Exec(context.Background(), `CREATE TABLE v31_truncate(id bigint)`); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.conn(t, major).Exec(context.Background(), `INSERT INTO v31_truncate SELECT generate_series(1,10001)`); err != nil {
			t.Fatal(err)
		}
		target, secrets := fixture.target(major, "postgres", v31AdminPassword)
		snapshot, err := New().RunQuery(context.Background(), target, secrets, `SELECT id FROM v31_truncate ORDER BY id`, 10000)
		if err != nil {
			t.Fatal(err)
		}
		if !snapshot.Truncated || len(snapshot.Rows) != 10000 || snapshot.ReadRows != 10000 || !strings.Contains(snapshot.Notice, "10000") {
			t.Fatalf("PG%d truncation snapshot=%+v", major, snapshot)
		}
		path := filepath.Join(t.TempDir(), "truncated.csv")
		dispatcher := core.NewDispatcher()
		outcomes := make(chan *export.Outcome, 1)
		dispatcher.Subscribe(func(event core.Event) {
			if event.Kind == core.EventExport && event.State == "succeeded" {
				outcomes <- event.Payload.(*export.Outcome)
			}
		})
		service := export.NewService(dispatcher)
		if _, err := service.StartSync(context.Background(), export.Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true}); err != nil {
			t.Fatal(err)
		}
		service.Close()
		outcome := <-outcomes
		records := v31ReadExportCSV(t, path)
		if outcome.RowsWritten != 10000 || len(records) != 10001 || outcome.Bytes != int64(len(v31ReadFile(t, path))) {
			t.Fatalf("PG%d outcome=%+v records=%d", major, outcome, len(records))
		}
		t.Logf("PG%d source_rows=10001 preview_rows=10000 truncated=true outcome_rows=10000 csv_records=10001 bytes=%d", major, outcome.Bytes)
	}
}

func testV31C3327(t *testing.T, fixture *v31CatalogFixture) {
	type outcome struct {
		major int
		path  string
		data  []byte
		err   error
	}
	paths := map[int]string{}
	for _, major := range []int{15, 16} {
		paths[major] = filepath.Join(t.TempDir(), fmt.Sprintf("pg%d.csv", major))
	}
	start := make(chan struct{})
	results := make(chan outcome, 2)
	for _, major := range []int{15, 16} {
		go func(major int, path string) {
			<-start
			target, secrets := fixture.target(major, "postgres", v31AdminPassword)
			marker := fmt.Sprintf("pg%d", major)
			snapshot, err := New().RunQuery(context.Background(), target, secrets,
				`SELECT '`+marker+`' AS marker, current_database() AS database`, 10)
			if err != nil {
				results <- outcome{major: major, path: path, err: err}
				return
			}
			service := export.NewService(core.NewDispatcher())
			_, err = service.StartSync(context.Background(), export.Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true})
			service.Close()
			if err != nil {
				results <- outcome{major: major, path: path, err: err}
				return
			}
			data, err := os.ReadFile(path)
			results <- outcome{major: major, path: path, data: data, err: err}
		}(major, paths[major])
	}
	close(start)
	byMajor := map[int]outcome{}
	for i := 0; i < 2; i++ {
		item := <-results
		if item.err != nil {
			t.Fatal(item.err)
		}
		byMajor[item.major] = item
	}
	for _, major := range []int{15, 16} {
		item := byMajor[major]
		records := v31ReadExportCSV(t, item.path)
		wantMarker := fmt.Sprintf("pg%d", major)
		if len(records) != 2 || records[1][0] != wantMarker || records[1][1] != v31Database {
			t.Fatalf("PG%d crossover output=%q", major, records)
		}
		t.Logf("PG%d marker=%s database=%s sha256=%x isolated=true", major, wantMarker, records[1][1], sha256.Sum256(item.data))
	}
	if reflect.DeepEqual(byMajor[15].data, byMajor[16].data) {
		t.Fatal("temporary environment outputs unexpectedly equal")
	}
}

func v31SeedE2E(t *testing.T, fixture *v31CatalogFixture, major int) {
	t.Helper()
	statements := []string{
		`DROP TABLE IF EXISTS v31_e2e`,
		`CREATE TABLE v31_e2e(id bigint, amount numeric, label text, happened_at timestamptz)`,
		`INSERT INTO v31_e2e VALUES
		 (1, 9007199254740993, 'precise', '2024-01-01T00:00:00.123456Z'),
		 (2, 0.10000000000000001, 'fraction', '2024-01-02T01:02:03Z'),
		 (3, NULL, 'null', NULL)`,
	}
	for _, statement := range statements {
		if _, err := fixture.conn(t, major).Exec(context.Background(), statement); err != nil {
			t.Fatal(err)
		}
	}
}

func v31SnapshotText(snapshot *core.ResultSnapshot) [][]string {
	rows := make([][]string, len(snapshot.Rows))
	for i, row := range snapshot.Rows {
		rows[i] = make([]string, len(row))
		for j, cell := range row {
			rows[i][j] = cell.Text
		}
	}
	return rows
}
