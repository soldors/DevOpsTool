//go:build live && windows

package postgres

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestV33C3556PermissionsReadback(t *testing.T) {
	pg15 := newV33PG(t, 15)
	pg16 := newV33PG(t, 16)
	v33AssertRoleSample(t, pg15, "C3556")
	v33AssertRoleSample(t, pg16, "C3557")
	t.Run("C3558", func(t *testing.T) {
		target, secrets := pg16.target()
		snap, err := New().RunQuery(context.Background(), target, secrets, `SELECT current_setting('transaction_read_only')`, 10)
		if err != nil {
			t.Fatal(err)
		}
		if snap.Permission != core.PermissionReadOnly || len(snap.Rows) != 1 || snap.Rows[0][0].Text != "on" {
			t.Fatalf("read-only snapshot permission=%q rows=%+v", snap.Permission, snap.Rows)
		}
		if _, err := New().RunQuery(context.Background(), target, secrets, `CREATE TEMP TABLE forbidden(id integer)`, 10); !core.IsKind(err, core.ErrPermission) {
			t.Fatalf("read-only transaction error = %v", err)
		}
	})
	t.Run("C3559", func(t *testing.T) {
		target, secrets := pg16.target()
		_, err := New().RunQuery(context.Background(), target, secrets, `INSERT INTO mixed.visible VALUES (1)`, 10)
		if !core.IsKind(err, core.ErrPermission) {
			t.Fatalf("write rejection error = %v", err)
		}
		var count int
		if err := pg16.conn.QueryRow(context.Background(), `SELECT count(*) FROM mixed.visible`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("rejected write changed row count to %d", count)
		}
	})
	t.Run("C3560", func(t *testing.T) {
		pg16.exec(t, `CREATE FUNCTION mixed.raise_secret() RETURNS text LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic v33-ro-pw marker'; END $$`)
		pg16.exec(t, `GRANT EXECUTE ON FUNCTION mixed.raise_secret() TO v33_ro`)
		target, secrets := pg16.target()
		_, err := New().RunQuery(context.Background(), target, secrets, `SELECT mixed.raise_secret()`, 10)
		if !core.IsKind(err, core.ErrInternal) {
			t.Fatalf("server error classification = %v", err)
		}
		v33AssertSafeError(t, err, secrets)
		if !strings.Contains(err.Error(), "******") {
			t.Fatalf("redaction did not replace the marked secret: %v", err)
		}
	})
}

func v33AssertRoleSample(t *testing.T, pg *v33PG, round string) {
	t.Helper()
	t.Run(round, func(t *testing.T) {
		target, secrets := pg.target()
		info, err := New().Ping(context.Background(), target, secrets)
		if err != nil || info.Permission != core.PermissionReadOnly {
			t.Fatalf("role ping info=%+v err=%v", info, err)
		}
		relations, page := v33ReadRelations(t, pg, "mixed")
		if !reflect.DeepEqual(v33RelationNames(relations), []string{"partial", "visible"}) || page.Total != 2 {
			t.Fatalf("role relation projection=%v page=%+v", v33RelationNames(relations), page)
		}
		columns, page := v33ReadColumns(t, pg, "mixed", "partial")
		if !reflect.DeepEqual(v33ColumnNames(columns), []string{"allowed"}) || page.Total != 1 {
			t.Fatalf("role column projection=%v page=%+v", v33ColumnNames(columns), page)
		}
		hidden, hiddenPage, err := New().Columns(context.Background(), target, secrets, v33Database, "mixed", "hidden", core.Paging{Limit: 100})
		if err != nil || len(hidden) != 0 || hiddenPage.Total != 0 {
			t.Fatalf("hidden relation projection=%v page=%+v err=%v", hidden, hiddenPage, err)
		}
	})
}
