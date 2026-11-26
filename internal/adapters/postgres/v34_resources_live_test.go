//go:build live

package postgres

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func v34ConnectionCount(t *testing.T, pg *v34PG) int {
	t.Helper()
	var count int
	if err := pg.conn.QueryRow(context.Background(), `SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE application_name='OpsTool' AND pid<>pg_backend_pid()`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func v34WaitNoConnections(t *testing.T, pg *v34PG) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if v34ConnectionCount(t, pg) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("PG%d OpsTool connections did not drain: %d", pg.major, v34ConnectionCount(t, pg))
}

func v34ResourceRef(t *testing.T, pg *v34PG, relation string) browse.ObjectRef {
	t.Helper()
	target, _ := pg.target()
	return browse.ObjectRef{AssetID: target.AssetID, Driver: target.Driver, Database: target.Database, Schema: "catalog", Relation: relation, Kind: browse.ObjectTable}
}

func TestC3641CatalogResourcesAndSecurity(t *testing.T) {
	pg := newV34PG(t, 16)
	target, secrets := pg.target()
	adapter := New()
	t.Run("C3641_failure_release", func(t *testing.T) {
		ref := v34ResourceRef(t, pg, "metadata")
		pg.exec(t, `REVOKE SELECT ON catalog.metadata FROM v34_ro`)
		_, err := adapter.ColumnsForRef(context.Background(), target, secrets, ref, core.Paging{})
		pg.exec(t, `GRANT SELECT ON catalog.metadata TO v34_ro`)
		if !core.IsKind(err, core.ErrPermission) {
			t.Fatalf("permission error=%v", err)
		}
		v34WaitNoConnections(t, pg)
	})
	t.Run("C3642_cancel_release", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := adapter.ColumnsForRef(ctx, target, secrets, v34ResourceRef(t, pg, "metadata"), core.Paging{})
		if !core.IsKind(err, core.ErrCanceled) && !core.IsKind(err, core.ErrTimeout) {
			t.Fatalf("cancel error=%v", err)
		}
		v34WaitNoConnections(t, pg)
	})
	t.Run("C3643_interleaved", func(t *testing.T) {
		const workers = 12
		refs := []browse.ObjectRef{v34ResourceRef(t, pg, "metadata"), v34ResourceRef(t, pg, "empty_table")}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				_, err := adapter.ColumnsForRef(ctx, target, secrets, refs[i%len(refs)], core.Paging{Limit: 100})
				errs <- err
			}(i)
		}
		peak := 0
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		for {
			select {
			case <-done:
				goto drained
			default:
				if count := v34ConnectionCount(t, pg); count > peak {
					peak = count
				}
				time.Sleep(2 * time.Millisecond)
			}
		}
	drained:
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		if peak > workers {
			t.Fatalf("peak connections=%d workers=%d", peak, workers)
		}
		v34WaitNoConnections(t, pg)
		t.Logf("interleaved workers=%d peakConnections=%d finalConnections=0", workers, peak)
	})
	t.Run("C3644_ten_cold_reopens", func(t *testing.T) {
		ref := v34ResourceRef(t, pg, "metadata")
		for i := 0; i < 10; i++ {
			page, err := adapter.ColumnsForRef(context.Background(), target, secrets, ref, core.Paging{})
			if err != nil || len(page.Columns) != 5 {
				t.Fatalf("reopen %d page=%+v err=%v", i, page, err)
			}
			v34WaitNoConnections(t, pg)
		}
	})
	t.Run("C3645_redaction", func(t *testing.T) {
		marker := secrets["password"]
		pgErr := &pgconn.PgError{Code: "XX000", Severity: "ERROR", Message: "synthetic failure " + marker}
		classified := classify(pgErr, "postgres.columns", secrets)
		if strings.Contains(classified.Message, marker) || strings.Contains(classified.Error(), marker) {
			t.Fatalf("secret leaked through classified error: %v", classified)
		}
		ref := v34ResourceRef(t, pg, `x"; DROP TABLE catalog.metadata; --`)
		_, err := adapter.ColumnsForRef(context.Background(), target, secrets, ref, core.Paging{})
		if !core.IsKind(err, core.ErrNotFound) || strings.Contains(err.Error(), "DROP TABLE") {
			t.Fatalf("unsafe input diagnostic=%v", err)
		}
		var remains bool
		if err := pg.conn.QueryRow(context.Background(), `SELECT to_regclass('catalog.metadata') IS NOT NULL`).Scan(&remains); err != nil || !remains {
			t.Fatalf("metadata table changed after malicious input: remains=%v err=%v", remains, err)
		}
		v34WaitNoConnections(t, pg)
		t.Log(fmt.Sprintf("redaction marker present=%v finalConnections=%d", strings.Contains(classified.Message, marker), v34ConnectionCount(t, pg)))
	})
}
