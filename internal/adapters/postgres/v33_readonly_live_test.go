//go:build live && windows

package postgres

import (
	"context"
	"testing"

	"opstool/internal/core"
)

func TestV33C3426ReadOnlyPath(t *testing.T) {
	pg15 := newV33PG(t, 15)
	pg16 := newV33PG(t, 16)
	for _, pg := range []*v33PG{pg15, pg16} {
		target, secrets := pg.target()
		adapter := New()
		adapter.ReadOnlySession = true
		t.Run("C3426", func(t *testing.T) {
			snapshot, err := adapter.RunQuery(context.Background(), target, secrets, `SELECT 1 AS value`, 10)
			if err != nil || len(snapshot.Rows) != 1 || snapshot.Rows[0][0].Text != "1" || snapshot.Permission != core.PermissionReadOnly {
				t.Fatalf("PG%d SELECT = %+v, %v", pg.major, snapshot, err)
			}
		})
		t.Run("C3427", func(t *testing.T) {
			snapshot, err := adapter.RunQuery(context.Background(), target, secrets, `WITH x AS (SELECT 1 AS n) SELECT n FROM x`, 10)
			if err != nil || len(snapshot.Rows) != 1 || snapshot.Rows[0][0].Text != "1" {
				t.Fatalf("PG%d read-only CTE = %+v, %v", pg.major, snapshot, err)
			}
		})
		t.Run("C3428", func(t *testing.T) {
			_, err := adapter.RunQuery(context.Background(), target, secrets, `WITH x AS (INSERT INTO mixed.visible(id) VALUES (1) RETURNING id) SELECT * FROM x`, 10)
			if !core.IsKind(err, core.ErrPermission) {
				t.Fatalf("PG%d write CTE classification = %v", pg.major, err)
			}
		})
		t.Run("C3429", func(t *testing.T) {
			_, err := adapter.RunQuery(context.Background(), target, secrets, `SELECT * FROM mixed.visible FOR UPDATE`, 10)
			if !core.IsKind(err, core.ErrPermission) {
				t.Fatalf("PG%d locking query classification = %v", pg.major, err)
			}
		})
		t.Run("C3430", func(t *testing.T) {
			_, beforeErr := adapter.RunQuery(context.Background(), target, secrets, `WITH x AS (INSERT INTO mixed.visible(id) VALUES (2) RETURNING id) SELECT * FROM x`, 10)
			if !core.IsKind(beforeErr, core.ErrPermission) {
				t.Fatalf("PG%d initial error = %v", pg.major, beforeErr)
			}
			snapshot, err := adapter.RunQuery(context.Background(), target, secrets, `SELECT count(*) AS n FROM mixed.visible`, 10)
			if err != nil || len(snapshot.Rows) != 1 || snapshot.Rows[0][0].Text != "0" {
				t.Fatalf("PG%d transaction reopen = %+v, %v", pg.major, snapshot, err)
			}
		})
	}
}
