package postgres

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
)

func TestSQLQueryReviewPostgresSnapshotByteLimit(t *testing.T) {
	const column = "内容"
	const budget = core.TextQueryByteLimit
	exact := strings.Repeat("a", budget-len(column))
	wide := strings.Repeat("b", 3*budget/4)
	binary := make([]byte, budget/2)
	for _, tc := range []struct {
		name      string
		rows      [][]any
		wantRows  int
		truncated bool
	}{
		{name: "exact", rows: [][]any{{exact}}, wantRows: 1},
		{name: "keeps-complete-prefix", rows: [][]any{{wide}, {wide}}, wantRows: 1, truncated: true},
		{name: "first-row-too-large", rows: [][]any{{exact + "a"}}, truncated: true},
		{name: "counts-retained-binary", rows: [][]any{{binary}}, truncated: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := &fakeRows{fields: []pgconn.FieldDescription{fd(column)}, values: tc.rows}
			reports := 0
			snapshot, err := buildSnapshot(src, core.PreviewRowLimit, target(), "SELECT v FROM t", core.PermissionReadOnly, time.Now(), func() { reports++ })
			if err != nil {
				t.Fatal(err)
			}
			retained := len(snapshot.Columns[0].Name)
			for _, row := range snapshot.Rows {
				for _, c := range row {
					retained += len(c.Text)
					if raw, ok := c.Value.([]byte); ok {
						retained += len(raw)
					}
				}
			}
			if snapshot.ReadRows != tc.wantRows || len(snapshot.Rows) != tc.wantRows || snapshot.Truncated != tc.truncated || retained > budget || reports != 1 {
				t.Fatalf("rows=%d truncated=%v retained=%d progress=%d", snapshot.ReadRows, snapshot.Truncated, retained, reports)
			}
			if tc.truncated && !strings.Contains(snapshot.Notice, "字节上限") {
				t.Fatalf("missing byte limit notice: %q", snapshot.Notice)
			}
		})
	}
}

func TestSQLQueryReviewPostgresColumnNameBudget(t *testing.T) {
	src := &fakeRows{fields: []pgconn.FieldDescription{fd(strings.Repeat("a", core.TextQueryByteLimit+1))}}
	snapshot, err := buildSnapshot(src, core.PreviewRowLimit, target(), "", core.PermissionReadOnly, time.Now())
	if snapshot != nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("out-of-budget column metadata returned snapshot=%t err=%v", snapshot != nil, err)
	}
}
