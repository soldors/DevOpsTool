//go:build live && windows

package postgres

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/export"
	"opstool/internal/core/result"
)

func TestV31C31ResultLive(t *testing.T) {
	fixture := newV31CatalogFixture(t)
	t.Run("C3210", func(t *testing.T) { testV31C3210(t, fixture) })
	t.Run("C3241", func(t *testing.T) { testV31C3241(t, fixture) })
	t.Run("C3242", func(t *testing.T) { testV31C3242(t, fixture) })
}

func testV31C3210(t *testing.T, fixture *v31CatalogFixture) {
	evidence := make(map[string]any)
	for _, major := range []int{15, 16} {
		conn := fixture.conn(t, major)
		statements := []string{
			`DROP TABLE IF EXISTS v31_result_raw`,
			`CREATE TABLE v31_result_raw(id bigint, amount numeric, label text)`,
			`INSERT INTO v31_result_raw VALUES
			 (9007199254740992, 0.10000000000000001, 'base'),
			 (9007199254740993, 1.2300, 'precise'),
			 (2, 1e100, 'exponent'),
			 (NULL, NULL, 'null')`,
		}
		for _, statement := range statements {
			if _, err := conn.Exec(context.Background(), statement); err != nil {
				t.Fatalf("PG%d seed numeric evidence: %v", major, err)
			}
		}
		target, secrets := fixture.target(major, "postgres", v31AdminPassword)
		snapshot, err := New().RunQuery(context.Background(), target, secrets,
			`SELECT id, amount, label FROM v31_result_raw ORDER BY id NULLS LAST`, 100)
		if err != nil {
			t.Fatalf("PG%d RunQuery: %v", major, err)
		}
		if got := []string{snapshot.Columns[0].TypeName, snapshot.Columns[1].TypeName, snapshot.Columns[2].TypeName}; !reflect.DeepEqual(got, []string{"int8", "numeric", "text"}) {
			t.Fatalf("PG%d snapshot types = %q", major, got)
		}
		rows, err := conn.Query(context.Background(),
			`SELECT id::text, amount::text, label FROM v31_result_raw ORDER BY id NULLS LAST`)
		if err != nil {
			t.Fatal(err)
		}
		var raw [][]string
		for rows.Next() {
			var id, amount sql.NullString
			var label string
			if err := rows.Scan(&id, &amount, &label); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			raw = append(raw, []string{id.String, amount.String, label})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()
		if len(raw) != len(snapshot.Rows) {
			t.Fatalf("PG%d raw rows=%d snapshot rows=%d", major, len(raw), len(snapshot.Rows))
		}
		for i, want := range raw {
			got := []string{snapshot.Rows[i][0].Text, snapshot.Rows[i][1].Text, snapshot.Rows[i][2].Text}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("PG%d raw row %d = %q, want %q", major, i, got, want)
			}
		}
		if snapshot.Rows[3][0].Value != nil || snapshot.Rows[3][1].Value != nil {
			t.Fatalf("PG%d NULL mapping changed: %+v", major, snapshot.Rows[3])
		}
		view := result.New(snapshot)
		if err := view.Sort([]result.SortKey{{Column: 1}}); err != nil {
			t.Fatal(err)
		}
		if got := v31LiveLabels(view.Rows()); !reflect.DeepEqual(got, []string{"null", "base", "precise", "exponent"}) {
			t.Fatalf("PG%d numeric sort = %q", major, got)
		}
		if err := view.Filter([]result.Filter{{Column: 1, Op: result.OpGt, Value: "1"}}); err != nil {
			t.Fatal(err)
		}
		if got := v31LiveLabels(view.Rows()); !reflect.DeepEqual(got, []string{"precise", "exponent"}) {
			t.Fatalf("PG%d numeric filter = %q", major, got)
		}
		literalSnapshot, err := New().RunQuery(context.Background(), target, secrets,
			`SELECT 1.2300::numeric AS scaled, 10e-1::numeric AS exponent`, 10)
		if err != nil {
			t.Fatal(err)
		}
		var scaled, exponent string
		if err := conn.QueryRow(context.Background(),
			`SELECT (1.2300::numeric)::text, (10e-1::numeric)::text`).Scan(&scaled, &exponent); err != nil {
			t.Fatal(err)
		}
		if literalSnapshot.Rows[0][0].Text != scaled || literalSnapshot.Rows[0][1].Text != exponent {
			t.Fatalf("PG%d literal raw mismatch: snapshot=%q,%q direct=%q,%q", major,
				literalSnapshot.Rows[0][0].Text, literalSnapshot.Rows[0][1].Text, scaled, exponent)
		}
		var version string
		if err := conn.QueryRow(context.Background(), `SELECT current_setting('server_version_num')`).Scan(&version); err != nil {
			t.Fatal(err)
		}
		wantVersion := "150003"
		if major == 16 {
			wantVersion = "160003"
		}
		if version != wantVersion {
			t.Fatalf("PG%d version=%q, want %q", major, version, wantVersion)
		}
		key := "pg15"
		if major == 16 {
			key = "pg16"
		}
		evidence[key] = map[string]any{
			"version":  version,
			"raw":      raw,
			"literal":  []string{scaled, exponent},
			"sorted":   []string{"null", "base", "precise", "exponent"},
			"filtered": []string{"precise", "exponent"},
		}
		t.Logf("PG%s version=%s raw=%q literal=%q sorted=null,base,precise,exponent filtered=precise,exponent",
			map[int]string{15: "15", 16: "16"}[major], version, raw, []string{scaled, exponent})
	}
	if dir := os.Getenv("OPSTOOL_V31_RESULT_EVIDENCE"); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		data, err := json.MarshalIndent(evidence, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "C3210-raw-values.json"), append(data, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func testV31C3241(t *testing.T, fixture *v31CatalogFixture) {
	evidence := make(map[string]any)
	for _, major := range []int{15, 16} {
		v31SeedResultSort(t, fixture, major)
		target, secrets := fixture.target(major, "postgres", v31AdminPassword)
		snapshot, err := New().RunQuery(context.Background(), target, secrets,
			`SELECT id, amount, label, happened_at FROM v31_result_sort ORDER BY id NULLS LAST`, 100)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := fixture.conn(t, major).Query(context.Background(),
			`SELECT label FROM v31_result_sort ORDER BY amount NULLS FIRST, id NULLS LAST`)
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for rows.Next() {
			var label string
			if err := rows.Scan(&label); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			want = append(want, label)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()
		view := result.New(snapshot)
		if err := view.Sort([]result.SortKey{{Column: 1}}); err != nil {
			t.Fatal(err)
		}
		got := make([]string, 0, view.Total())
		indices := make([]int, 0, view.Total())
		for _, row := range view.Rows() {
			got = append(got, row.Cells[2].Text)
			indices = append(indices, row.Index)
			if row.RowID != result.RowID(row.Index) {
				t.Fatalf("PG%d sorted identity mismatch: %+v", major, row)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("PG%d PG sort=%q view sort=%q", major, want, got)
		}
		key := map[int]string{15: "pg15", 16: "pg16"}[major]
		evidence[key] = map[string]any{"labels": got, "source_indices": indices}
		t.Logf("PG%d real_sample_rows=%d sorted_labels=%q source_indices=%v", major, view.Total(), got, indices)
	}
	v31WriteResultEvidence(t, "C3241-pg-sort.json", evidence)
}

func testV31C3242(t *testing.T, fixture *v31CatalogFixture) {
	evidence := make(map[string]any)
	for _, major := range []int{15, 16} {
		v31SeedResultSort(t, fixture, major)
		target, secrets := fixture.target(major, "postgres", v31AdminPassword)
		snapshot, err := New().RunQuery(context.Background(), target, secrets,
			`SELECT id, amount, label, happened_at FROM v31_result_sort ORDER BY id NULLS LAST`, 100)
		if err != nil {
			t.Fatal(err)
		}
		view := result.New(snapshot)
		if err := view.Sort([]result.SortKey{{Column: 1}}); err != nil {
			t.Fatal(err)
		}
		if err := view.Filter([]result.Filter{
			{Column: 1, Op: result.OpGe, Value: "1"},
			{Column: 2, Op: result.OpContains, Value: "ALPHA"},
		}); err != nil {
			t.Fatal(err)
		}
		rows, err := fixture.conn(t, major).Query(context.Background(),
			`SELECT label FROM v31_result_sort WHERE amount >= 1 AND label ILIKE '%alpha%' ORDER BY amount NULLS FIRST, id`)
		if err != nil {
			t.Fatal(err)
		}
		var wantLabels []string
		for rows.Next() {
			var label string
			if err := rows.Scan(&label); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			wantLabels = append(wantLabels, label)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()
		page := view.Rows()
		gotLabels := make([]string, len(page))
		order := make([]int, len(page))
		for i, row := range page {
			gotLabels[i] = row.Cells[2].Text
			order[i] = row.Index
		}
		if !reflect.DeepEqual(gotLabels, wantLabels) {
			t.Fatalf("PG%d filtered labels=%q want=%q", major, gotLabels, wantLabels)
		}
		path := filepath.Join(t.TempDir(), "pg-filtered.csv")
		service := export.NewService(core.NewDispatcher())
		if _, err := service.StartSync(context.Background(), export.Request{
			TargetPath: path, Snapshot: snapshot, Order: order, IncludeHeader: true,
		}); err != nil {
			t.Fatal(err)
		}
		service.Close()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) < 3 || !bytes.Equal(data[:3], []byte{0xEF, 0xBB, 0xBF}) {
			t.Fatal("PG export missing BOM")
		}
		records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		wantRecords := [][]string{{"id", "amount", "label", "happened_at"}}
		for _, index := range order {
			row := snapshot.Rows[index]
			wantRecords = append(wantRecords, []string{row[0].Text, row[1].Text, row[2].Text, row[3].Text})
		}
		if !reflect.DeepEqual(records, wantRecords) {
			t.Fatalf("PG%d CSV readback=%q want=%q", major, records, wantRecords)
		}
		key := map[int]string{15: "pg15", 16: "pg16"}[major]
		evidence[key] = map[string]any{"labels": gotLabels, "source_indices": order, "csv": records}
		t.Logf("PG%d filtered_labels=%q source_indices=%v csv_rows=%d independent_readback=true", major, gotLabels, order, len(records)-1)
	}
	v31WriteResultEvidence(t, "C3242-csv.json", evidence)
}

func v31SeedResultSort(t *testing.T, fixture *v31CatalogFixture, major int) {
	t.Helper()
	statements := []string{
		`DROP TABLE IF EXISTS v31_result_sort`,
		`CREATE TABLE v31_result_sort(id bigint, amount numeric, label text, happened_at timestamptz)`,
		`INSERT INTO v31_result_sort VALUES
		 (1, 0.1, 'alpha-base', '2024-01-01T00:00:00Z'),
		 (2, 1.2300, 'Alpha-Precise', '2024-01-01T00:00:01Z'),
		 (3, 1e100, 'exponent', '2024-01-01T00:00:02Z'),
		 (4, -2, 'negative', '2024-01-01T00:00:03Z'),
		 (5, 9007199254740993.0000000001, 'big', '2024-01-01T00:00:04Z'),
		 (6, NULL, 'null-amount', NULL),
		 (7, 2, 'beta', '2024-01-01T00:00:06Z'),
		 (8, 10, 'ALPHA-ten', '2024-01-01T00:00:07Z')`,
	}
	for _, statement := range statements {
		if _, err := fixture.conn(t, major).Exec(context.Background(), statement); err != nil {
			t.Fatalf("PG%d seed result sort: %v", major, err)
		}
	}
}

func v31WriteResultEvidence(t *testing.T, name string, value any) {
	t.Helper()
	dir := os.Getenv("OPSTOOL_V31_RESULT_EVIDENCE")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func v31LiveLabels(rows []result.PageRow) []string {
	labels := make([]string, len(rows))
	for i, row := range rows {
		labels[i] = row.Cells[2].Text
	}
	return labels
}
