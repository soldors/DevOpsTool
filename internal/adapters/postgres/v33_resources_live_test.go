//go:build live && windows

package postgres

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

type v33ResourceMeasurement struct {
	Duration  time.Duration
	Allocated uint64
	Rows      int
	Total     int64
}

func v33MeasureRelations(t *testing.T, pg *v33PG, schema string, page core.Paging) v33ResourceMeasurement {
	t.Helper()
	target, secrets := pg.target()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	started := time.Now()
	rows, gotPage, err := New().Relations(context.Background(), target, secrets, v33Database, schema, page)
	elapsed := time.Since(started)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	return v33ResourceMeasurement{Duration: elapsed, Allocated: after.TotalAlloc - before.TotalAlloc, Rows: len(rows), Total: gotPage.Total}
}

func v33ConnectionCount(t *testing.T, pg *v33PG) int {
	t.Helper()
	var count int
	if err := pg.conn.QueryRow(context.Background(), `SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid()`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

type v33LiveSecrets struct{ secrets core.Secrets }

func (r v33LiveSecrets) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return r.secrets, nil
}

func TestV33C3391Resources(t *testing.T) {
	pg := newV33PG(t, 16)
	baselineConnections := v33ConnectionCount(t, pg)
	var seed strings.Builder
	seed.WriteString(`CREATE SCHEMA resource_many; GRANT USAGE ON SCHEMA resource_many TO v33_ro;`)
	for i := 1; i <= 1000; i++ {
		name := QuoteQualified("resource_many", fmt.Sprintf("r%04d", i))
		fmt.Fprintf(&seed, `CREATE TABLE %s(id integer); GRANT SELECT ON %s TO v33_ro;`, name, name)
	}
	pg.exec(t, seed.String())
	t.Run("C3391", func(t *testing.T) {
		measurement := v33MeasureRelations(t, pg, "mixed", core.Paging{Limit: 100})
		connections := v33ConnectionCount(t, pg)
		if measurement.Rows != 2 || measurement.Total != 2 || connections != baselineConnections {
			t.Fatalf("small baseline mismatch: measurement=%+v connections=%d baseline=%d", measurement, connections, baselineConnections)
		}
		t.Logf("small rows=%d total=%d duration=%s allocated=%d connections=%d", measurement.Rows, measurement.Total, measurement.Duration, measurement.Allocated, connections)
	})
	t.Run("C3392", func(t *testing.T) {
		measurement := v33MeasureRelations(t, pg, "resource_many", core.Paging{Limit: 1000})
		connections := v33ConnectionCount(t, pg)
		if measurement.Rows != 1000 || measurement.Total != 1000 || connections != baselineConnections {
			t.Fatalf("thousand-object page mismatch: measurement=%+v connections=%d", measurement, connections)
		}
		t.Logf("thousand rows=%d total=%d duration=%s allocated=%d connections=%d", measurement.Rows, measurement.Total, measurement.Duration, measurement.Allocated, connections)
	})
	t.Run("C3393", func(t *testing.T) {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		started := time.Now()
		rows := 0
		for offset := 0; offset < 1000; offset += 100 {
			measurement := v33MeasureRelations(t, pg, "resource_many", core.Paging{Offset: offset, Limit: 100})
			if measurement.Rows != 100 || measurement.Total != 1000 {
				t.Fatalf("page offset=%d measurement=%+v", offset, measurement)
			}
			rows += measurement.Rows
		}
		elapsed := time.Since(started)
		runtime.ReadMemStats(&after)
		connections := v33ConnectionCount(t, pg)
		if rows != 1000 || connections != baselineConnections {
			t.Fatalf("multi-page total mismatch: rows=%d connections=%d", rows, connections)
		}
		t.Logf("multipage pages=10 rows=%d duration=%s allocated=%d connections=%d", rows, elapsed, after.TotalAlloc-before.TotalAlloc, connections)
	})
	t.Run("C3394", func(t *testing.T) {
		events := core.NewDispatcher()
		terminals := make(chan core.Event, 32)
		cancelSubscribe := events.Subscribe(func(event core.Event) {
			if core.BrowseState(event.State).Terminal() {
				terminals <- event
			}
		})
		defer cancelSubscribe()
		target, secrets := pg.target()
		service := browse.NewService(events, v33LiveSecrets{secrets: secrets})
		service.RegisterReader(core.DriverPostgres, New())
		stopSampler := make(chan struct{})
		peak := make(chan int, 1)
		samplerErr := make(chan error, 1)
		var sampler sync.WaitGroup
		sampler.Add(1)
		go func() {
			defer sampler.Done()
			max := baselineConnections
			ticker := time.NewTicker(2 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopSampler:
					peak <- max
					return
				case <-ticker.C:
					var count int
					err := pg.conn.QueryRow(context.Background(), `SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid()`).Scan(&count)
					if err != nil {
						samplerErr <- err
						return
					}
					if count > max {
						max = count
					}
				}
			}
		}()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		started := time.Now()
		const requests = 8
		for i := 0; i < requests; i++ {
			sessionID := core.SessionID(fmt.Sprintf("resource-%d", i))
			if _, err := service.Start(context.Background(), target, sessionID, 1, browse.BrowseRequest{
				Kind: browse.KindRelations, Database: v33Database, Schema: "resource_many", Page: core.Paging{Limit: 100},
			}); err != nil {
				t.Fatal(err)
			}
		}
		for i := 0; i < requests; i++ {
			select {
			case event := <-terminals:
				if event.State != string(core.BrowseReady) || event.Payload == nil {
					t.Fatalf("concurrent browse terminal = %+v", event)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("concurrent browse timed out")
			}
		}
		service.Close()
		elapsed := time.Since(started)
		runtime.ReadMemStats(&after)
		close(stopSampler)
		sampler.Wait()
		select {
		case err := <-samplerErr:
			t.Fatal(err)
		default:
		}
		maxConnections := <-peak
		remaining := v33ConnectionCount(t, pg)
		if maxConnections < 2 || maxConnections > requests || remaining != baselineConnections {
			t.Fatalf("concurrent connections peak=%d remaining=%d baseline=%d", maxConnections, remaining, baselineConnections)
		}
		t.Logf("concurrent requests=%d duration=%s allocated=%d peak_connections=%d remaining=%d", requests, elapsed, after.TotalAlloc-before.TotalAlloc, maxConnections, remaining)
	})
	t.Run("C3395", func(t *testing.T) {
		deadline := time.Now().Add(5 * time.Second)
		for v33ConnectionCount(t, pg) > baselineConnections && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		measurement := v33MeasureRelations(t, pg, "resource_many", core.Paging{Limit: 1000})
		connections := v33ConnectionCount(t, pg)
		if measurement.Rows != 1000 || measurement.Total != 1000 || connections != baselineConnections {
			t.Fatalf("post-release rerun mismatch: measurement=%+v connections=%d", measurement, connections)
		}
		t.Logf("released rerun rows=%d total=%d duration=%s allocated=%d connections=%d", measurement.Rows, measurement.Total, measurement.Duration, measurement.Allocated, connections)
	})
}
