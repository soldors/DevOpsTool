package postgres

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
	"opstool/internal/core/result"
)

func TestV31C31Preview(t *testing.T) {
	t.Run("C3238", func(t *testing.T) { testV31C3238(t) })
}

func testV31C3238(t *testing.T) {
	for _, tc := range []struct {
		total        int
		wantRows     int
		wantTruncate bool
	}{
		{total: core.PreviewRowLimit, wantRows: core.PreviewRowLimit, wantTruncate: false},
		{total: core.PreviewRowLimit + 1, wantRows: core.PreviewRowLimit, wantTruncate: true},
	} {
		rows := &fakeRows{
			fields: []pgconn.FieldDescription{fd("value")},
			values: make([][]any, tc.total),
		}
		for i := range rows.values {
			rows.values[i] = []any{strings.Repeat("v", i%17+1)}
		}
		snapshot, err := buildSnapshot(rows, core.PreviewRowLimit, target(), "SELECT value FROM t", core.PermissionReadOnly, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Rows) != tc.wantRows || snapshot.ReadRows != tc.wantRows || snapshot.Truncated != tc.wantTruncate {
			t.Fatalf("source=%d rows=%d read=%d truncated=%v", tc.total, len(snapshot.Rows), snapshot.ReadRows, snapshot.Truncated)
		}
		if tc.wantTruncate && !strings.Contains(snapshot.Notice, "10000") {
			t.Fatalf("truncation notice = %q", snapshot.Notice)
		}
		view := result.New(snapshot)
		if view.Total() != tc.wantRows {
			t.Fatalf("view total = %d, want %d", view.Total(), tc.wantRows)
		}
		last := view.Page(tc.wantRows-1, 10)
		if len(last) != 1 || last[0].Index != tc.wantRows-1 || last[0].RowID != result.RowID(tc.wantRows-1) {
			t.Fatalf("preview last row = %+v", last)
		}
		t.Logf("source_rows=%d preview_rows=%d read_rows=%d truncated=%v last_index=%d", tc.total,
			len(snapshot.Rows), snapshot.ReadRows, snapshot.Truncated, last[0].Index)
	}
}
