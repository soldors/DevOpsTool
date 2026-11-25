//go:build live && windows

package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"opstool/internal/core/result"
)

func TestV31C31ResultLive(t *testing.T) {
	fixture := newV31CatalogFixture(t)
	t.Run("C3210", func(t *testing.T) { testV31C3210(t, fixture) })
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

func v31LiveLabels(rows []result.PageRow) []string {
	labels := make([]string, len(rows))
	for i, row := range rows {
		labels[i] = row.Cells[2].Text
	}
	return labels
}
