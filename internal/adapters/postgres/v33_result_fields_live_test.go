//go:build live && windows

package postgres

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"opstool/internal/core"
)

func TestV33C3481ProtocolFields(t *testing.T) {
	pg15 := newV33PG(t, 15)
	pg16 := newV33PG(t, 16)
	if version := v33ServerVersion(t, pg15); !strings.HasPrefix(version, "15") {
		t.Fatalf("PG15 fixture reported %q", version)
	}
	if version := v33ServerVersion(t, pg16); !strings.HasPrefix(version, "16") {
		t.Fatalf("PG16 fixture reported %q", version)
	}

	t.Run("C3481", func(t *testing.T) {
		v33AssertNumericField(t, pg15)
	})
	t.Run("C3482", func(t *testing.T) {
		v33AssertNumericField(t, pg16)
	})
	t.Run("C3483", func(t *testing.T) {
		for _, pg := range []*v33PG{pg15, pg16} {
			target, secrets := pg.target()
			snapshot, err := New().RunQuery(context.Background(), target, secrets,
				`SELECT TIMESTAMPTZ '2024-01-01 12:34:56.123456+08' AS instant`, 10)
			if err != nil {
				t.Fatalf("PG%d timezone query: %v", pg.major, err)
			}
			if len(snapshot.Columns) != 1 || snapshot.Columns[0] != (core.Column{Name: "instant", TypeName: "timestamptz"}) {
				t.Fatalf("PG%d timezone fields = %+v", pg.major, snapshot.Columns)
			}
			cell := snapshot.Rows[0][0]
			if _, ok := cell.Value.(time.Time); !ok || cell.Text != "2024-01-01T04:34:56.123456Z" {
				t.Fatalf("PG%d timezone cell = %#v", pg.major, cell)
			}
		}
	})
	t.Run("C3484", func(t *testing.T) {
		const label = "神经外科／東京／مرحبا"
		for _, pg := range []*v33PG{pg15, pg16} {
			target, secrets := pg.target()
			snapshot, err := New().RunQuery(context.Background(), target, secrets,
				`SELECT '神经外科／東京／مرحبا' AS "诊断标签"`, 10)
			if err != nil {
				t.Fatalf("PG%d Unicode query: %v", pg.major, err)
			}
			if len(snapshot.Columns) != 1 || snapshot.Columns[0] != (core.Column{Name: "诊断标签", TypeName: "text"}) {
				t.Fatalf("PG%d Unicode fields = %+v", pg.major, snapshot.Columns)
			}
			cell := snapshot.Rows[0][0]
			if value, ok := cell.Value.(string); !ok || value != label || cell.Text != label {
				t.Fatalf("PG%d Unicode cell = %#v", pg.major, cell)
			}
		}
	})
	t.Run("C3485", func(t *testing.T) {
		for _, pg := range []*v33PG{pg15, pg16} {
			target, secrets := pg.target()
			snapshot, err := New().RunQuery(context.Background(), target, secrets,
				`SELECT generate_series(1, 5) AS sequence`, 2)
			if err != nil {
				t.Fatalf("PG%d truncation query: %v", pg.major, err)
			}
			if len(snapshot.Rows) != 2 || snapshot.ReadRows != 2 || !snapshot.Truncated || !strings.Contains(snapshot.Notice, "预览上限") {
				t.Fatalf("PG%d truncation = rows=%d read=%d truncated=%v notice=%q", pg.major, len(snapshot.Rows), snapshot.ReadRows, snapshot.Truncated, snapshot.Notice)
			}
			if snapshot.Rows[0][0].Text != "1" || snapshot.Rows[1][0].Text != "2" {
				t.Fatalf("PG%d truncated values = %+v", pg.major, snapshot.Rows)
			}
		}
	})
}

func v33AssertNumericField(t *testing.T, pg *v33PG) {
	t.Helper()
	target, secrets := pg.target()
	const number = "9007199254740993.00000000000000000001"
	snapshot, err := New().RunQuery(context.Background(), target, secrets,
		`SELECT 9007199254740993.00000000000000000001::numeric AS exact_amount`, 10)
	if err != nil {
		t.Fatalf("PG%d numeric query: %v", pg.major, err)
	}
	if len(snapshot.Columns) != 1 || snapshot.Columns[0] != (core.Column{Name: "exact_amount", TypeName: "numeric"}) {
		t.Fatalf("PG%d numeric fields = %+v", pg.major, snapshot.Columns)
	}
	cell := snapshot.Rows[0][0]
	if _, ok := cell.Value.(pgtype.Numeric); !ok || cell.Text != number {
		t.Fatalf("PG%d numeric cell = %#v, want %q", pg.major, cell, number)
	}
}
