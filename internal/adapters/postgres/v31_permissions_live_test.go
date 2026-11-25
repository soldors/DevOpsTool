//go:build live && windows

package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
	"opstool/internal/core/exec"
)

func TestV31C31PermissionsLive(t *testing.T) {
	fixture := newV31CatalogFixture(t)
	t.Run("C3301", func(t *testing.T) { testV31C3301(t, fixture) })
	t.Run("C3302", func(t *testing.T) { testV31C3302(t, fixture) })
	t.Run("C3303", func(t *testing.T) { testV31C3303(t, fixture) })
	t.Run("C3304", func(t *testing.T) { testV31C3304(t, fixture) })
	t.Run("C3305", func(t *testing.T) { testV31C3305(t, fixture) })
	t.Run("C3306", func(t *testing.T) { testV31C3306(t, fixture) })
	t.Run("C3307", func(t *testing.T) { testV31C3307(t, fixture) })
	t.Run("C3308", func(t *testing.T) { testV31C3308(t, fixture) })
	t.Run("C3310", func(t *testing.T) { testV31C3310(t, fixture) })
}

func testV31C3301(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := fixture.target(major, "v31_ro", v31ROPW)
		result, err := v31ExecRun(t, target, secrets, `SELECT id FROM v31_alpha.same_name`)
		if err != nil || result.Snapshot.Permission != core.PermissionReadOnly || len(result.Snapshot.Rows) != 0 {
			t.Fatalf("PG%d minimal SELECT result=%+v err=%v", major, result, err)
		}
		t.Logf("PG%d role=v31_ro select=returned rows=0 permission=read-only", major)
	}
}

func testV31C3302(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		conn := fixture.pg(major).connect(t, v31Database, "v31_ro", v31ROPW)
		defer conn.Close(context.Background())
		_, err := conn.Exec(context.Background(), `INSERT INTO v31_alpha.same_name VALUES (3302)`)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Fatalf("PG%d raw write error=%v pg=%+v", major, err, pgErr)
		}
		target, secrets := fixture.target(major, "v31_ro", v31ROPW)
		_, runErr := v31ExecRun(t, target, secrets, `INSERT INTO v31_alpha.same_name VALUES (3302)`)
		if !core.IsKind(runErr, core.ErrPermission) {
			t.Fatalf("PG%d adapter write error=%v", major, runErr)
		}
		var count int
		if err := conn.QueryRow(context.Background(), `SELECT count(*) FROM v31_alpha.same_name WHERE id=3302`).Scan(&count); err != nil || count != 0 {
			t.Fatalf("PG%d denied row count=%d err=%v", major, count, err)
		}
		t.Logf("PG%d sqlstate=42501 adapter_kind=permission inserted_rows=0", major)
	}
}

func testV31C3303(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		conn := fixture.pg(major).connect(t, v31Database, "v31_ro", v31ROPW)
		defer conn.Close(context.Background())
		tx, err := conn.BeginTx(context.Background(), pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		var setting string
		if err := tx.QueryRow(context.Background(), `SELECT current_setting('transaction_read_only')`).Scan(&setting); err != nil {
			tx.Rollback(context.Background())
			t.Fatal(err)
		}
		if err := tx.Rollback(context.Background()); err != nil {
			t.Fatal(err)
		}
		if setting != "on" {
			t.Fatalf("PG%d transaction_read_only=%q", major, setting)
		}
		t.Logf("PG%d transaction_read_only=%s", major, setting)
	}
}

func testV31C3304(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := fixture.target(major, "v31_none", "v31-none-pw")
		_, err := v31ExecRun(t, target, secrets, `SELECT * FROM v31_private.hidden`)
		if !core.IsKind(err, core.ErrPermission) || strings.Contains(err.Error(), secrets["password"]) {
			t.Fatalf("PG%d permission summary=%v", major, err)
		}
		t.Logf("PG%d kind=permission secret_scrubbed=true hidden_rows=0", major)
	}
}

func testV31C3305(t *testing.T, fixture *v31CatalogFixture) {
	v31QueryErrorRetry(t, fixture, 15)
}

func testV31C3306(t *testing.T, fixture *v31CatalogFixture) {
	v31QueryErrorRetry(t, fixture, 16)
}

func v31QueryErrorRetry(t *testing.T, fixture *v31CatalogFixture, major int) {
	t.Helper()
	target, secrets := fixture.target(major, "postgres", v31AdminPassword)
	first, err := v31ExecRun(t, target, secrets, `SELECT 42`)
	if err != nil || first.Snapshot.Rows[0][0].Text != "42" {
		t.Fatalf("PG%d first query result=%+v err=%v", major, first, err)
	}
	if _, err := v31ExecRun(t, target, secrets, `SELECT * FROM v31_missing_table`); !core.IsKind(err, core.ErrInternal) {
		t.Fatalf("PG%d SQL error=%v", major, err)
	}
	retry, err := v31ExecRun(t, target, secrets, `SELECT 43`)
	if err != nil || retry.RunID == first.RunID || retry.Snapshot.Rows[0][0].Text != "43" {
		t.Fatalf("PG%d retry result=%+v err=%v", major, retry, err)
	}
	t.Logf("PG%d normal=42 error=internal retry=43 run_ids_distinct=true", major)
}

func testV31C3307(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		targetA, secrets := fixture.target(major, "postgres", v31AdminPassword)
		targetB := targetA
		targetB.Database = "postgres"
		targetB.AssetID = core.NewAssetID()
		type outcome struct {
			database string
			runID    core.RunID
			err      error
			mismatch bool
		}
		start := make(chan struct{})
		results := make(chan outcome, 2)
		for _, target := range []core.Target{targetA, targetB} {
			go func(target core.Target) {
				<-start
				result, err := v31ExecRun(t, target, secrets, `SELECT current_database()`)
				if err != nil {
					results <- outcome{err: err}
					return
				}
				results <- outcome{database: result.Snapshot.Rows[0][0].Text, runID: result.RunID, mismatch: result.Snapshot.Target.Database != target.Database}
			}(target)
		}
		close(start)
		a, b := <-results, <-results
		if a.err != nil || b.err != nil || a.mismatch || b.mismatch || a.database == b.database || a.runID == b.runID {
			t.Fatalf("PG%d session outcomes=%+v %+v", major, a, b)
		}
		databases := map[string]bool{a.database: true, b.database: true}
		if !databases[v31Database] || !databases["postgres"] {
			t.Fatalf("PG%d session databases=%+v %+v", major, a, b)
		}
		t.Logf("PG%d databases=%s,%s run_ids_isolated=true target_drift=false", major, a.database, b.database)
	}
}

func testV31C3308(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		targetA, secrets := fixture.target(major, "postgres", v31AdminPassword)
		old, err := v31ExecRun(t, targetA, secrets, `SELECT current_database()`)
		if err != nil {
			t.Fatal(err)
		}
		targetB := targetA
		targetB.Database = "postgres"
		targetB.AssetID = core.NewAssetID()
		fresh, err := v31ExecRun(t, targetB, secrets, `SELECT current_database()`)
		if err != nil {
			t.Fatal(err)
		}
		if old.RunID == fresh.RunID || old.Snapshot.Target.Database != v31Database || fresh.Snapshot.Target.Database != "postgres" {
			t.Fatalf("PG%d rebound old=%+v fresh=%+v", major, old, fresh)
		}
		t.Logf("PG%d old_run=%s old_db=%s fresh_run=%s fresh_db=%s old_snapshot_unchanged=true", major,
			old.RunID, old.Snapshot.Target.Database, fresh.RunID, fresh.Snapshot.Target.Database)
	}
}

func testV31C3310(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, _ := fixture.target(major, "postgres", v31AdminPassword)
		secrets := core.Secrets{"username": "postgres", "password": "synthetic-wrong-secret"}
		_, err := New().RunQuery(context.Background(), target, secrets, `SELECT 1`, 10)
		if !core.IsKind(err, core.ErrAuth) || strings.Contains(err.Error(), secrets["password"]) {
			t.Fatalf("PG%d auth evidence=%v", major, err)
		}
		t.Logf("PG%d synthetic_data=true synthetic_password_scrubbed=true evidence_fields=target,state,kind,rows,duration", major)
	}
}

type v31ExecResolver struct {
	secrets core.Secrets
}

func (r v31ExecResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return r.secrets, nil
}

func v31ExecRequest(target core.Target, sql string) exec.Request {
	if target.AssetID == "" {
		target.AssetID = core.NewAssetID()
	}
	target.CredentialRef = "v31-synthetic-credential"
	return exec.Request{SessionID: core.NewSessionID(), Generation: 1, Target: target, SQL: sql, Preview: 10000, Timeout: 10 * time.Second}
}

func v31ExecRun(t *testing.T, target core.Target, secrets core.Secrets, sql string) (*exec.Result, error) {
	t.Helper()
	service := exec.NewService(core.NewDispatcher(), v31ExecResolver{secrets: secrets})
	service.RegisterRunner(core.DriverPostgres, New())
	defer service.Close()
	return service.Run(context.Background(), v31ExecRequest(target, sql))
}
