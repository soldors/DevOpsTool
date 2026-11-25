//go:build live && windows

package postgres

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"opstool/internal/core/sqltext"
)

func v33LogLocatedCorpus(t *testing.T, pg *v33PG) {
	t.Helper()
	version := v33ServerVersion(t, pg)
	target, secrets := pg.target()
	corpus := []string{
		`SELECT $标签$半;分号$标签$ AS value`,
		`SELECT 1 /* outer ; /* inner ; */ still ; */ AS value`,
		`SELECT E'a\'b;c' AS value`,
		`SELECT 1 AS "带;引号"`,
	}
	for _, query := range corpus {
		script := query + `; SELECT 2;`
		cursor := strings.Index(script, ";") - 1
		statement, ok := sqltext.Locate(script, cursor, 0)
		if !ok || statement.Text != query {
			t.Fatalf("PG%d located %+v, want %q", pg.major, statement, query)
		}
		snapshot, err := New().RunQuery(context.Background(), target, secrets, statement.Text, 10)
		if err != nil || len(snapshot.Rows) != 1 {
			t.Fatalf("PG%d execute %q: %+v, %v", pg.major, query, snapshot, err)
		}
		t.Logf("PG%d version=%s script_sha256=%x range=%d:%d text=%q value=%q", pg.major, version, sha256.Sum256([]byte(script)), statement.Start, statement.End, statement.Text, snapshot.Rows[0][0].Text)
	}
}

func TestV33C3446RawLogs(t *testing.T) {
	pg15 := newV33PG(t, 15)
	pg16 := newV33PG(t, 16)
	t.Run("C3446", func(t *testing.T) {
		if version := v33ServerVersion(t, pg15); !strings.HasPrefix(version, "15") {
			t.Fatalf("PG15 version = %s", version)
		}
		v33LogLocatedCorpus(t, pg15)
		t.Log(fmt.Sprintf("PG15 corpus_entries=%d", 4))
	})
	t.Run("C3447", func(t *testing.T) {
		if version := v33ServerVersion(t, pg16); !strings.HasPrefix(version, "16") {
			t.Fatalf("PG16 version = %s", version)
		}
		v33LogLocatedCorpus(t, pg16)
		t.Log(fmt.Sprintf("PG16 corpus_entries=%d", 4))
	})
}
