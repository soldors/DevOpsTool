//go:build live && windows

package postgres

import (
	"context"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/exec"
)

func TestV31C31RuntimeLive(t *testing.T) {
	fixture := newV31CatalogFixture(t)
	t.Run("C3311", func(t *testing.T) { testV31C3311(t, fixture) })
	t.Run("C3312", func(t *testing.T) { testV31C3312(t, fixture) })
	t.Run("C3317", func(t *testing.T) { testV31C3317(t, fixture) })
	t.Run("C3318", func(t *testing.T) { testV31C3318(t, fixture) })
}

func testV31C3311(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := fixture.target(major, "postgres", v31AdminPassword)
		events := core.NewDispatcher()
		terminal := make(chan core.Event, 1)
		events.Subscribe(func(event core.Event) {
			if event.Kind == core.EventRun && core.RunState(event.State).Terminal() {
				terminal <- event
			}
		})
		service := exec.NewService(events, v31ExecResolver{secrets: secrets})
		service.RegisterRunner(core.DriverPostgres, New())
		request := v31ExecRequest(target, `SELECT pg_sleep(10)`)
		request.Timeout = 30 * time.Second
		id, err := service.Start(context.Background(), request)
		if err != nil {
			t.Fatal(err)
		}
		v31WaitFor(t, "server-side pg_sleep", func() bool {
			return v31ActivityCount(t, fixture, major, `AND state='active' AND query LIKE 'SELECT pg_sleep%'`) == 1
		})
		var pid int
		var waitEvent *string
		if err := fixture.conn(t, major).QueryRow(context.Background(),
			`SELECT pid, wait_event_type FROM pg_catalog.pg_stat_activity WHERE datname=$1 AND state='active' AND query LIKE 'SELECT pg_sleep%'`,
			v31Database).Scan(&pid, &waitEvent); err != nil {
			service.Close()
			t.Fatal(err)
		}
		began := time.Now()
		service.Cancel(id)
		event := v31WaitTerminal(t, terminal, id)
		service.Close()
		if event.State != string(core.RunCanceled) || !core.IsKind(event.Err, core.ErrCanceled) {
			t.Fatalf("PG%d cancel terminal=%+v", major, event)
		}
		v31WaitFor(t, "canceled backend exit", func() bool {
			return v31ActivityCount(t, fixture, major, `AND pid=$2`, pid) == 0
		})
		if time.Since(began) > 3*time.Second {
			t.Fatalf("PG%d cancel too slow", major)
		}
		t.Logf("PG%d server_pid=%d wait_event=%s terminal=canceled backend_exit=true elapsed_ms=%d", major,
			pid, v31Nullable(waitEvent), time.Since(began).Milliseconds())
	}
}

func testV31C3312(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := fixture.target(major, "postgres", v31AdminPassword)
		events := core.NewDispatcher()
		terminal := make(chan core.Event, 1)
		events.Subscribe(func(event core.Event) {
			if event.Kind == core.EventRun && core.RunState(event.State).Terminal() {
				terminal <- event
			}
		})
		service := exec.NewService(events, v31ExecResolver{secrets: secrets})
		service.RegisterRunner(core.DriverPostgres, New())
		request := v31ExecRequest(target, `SELECT pg_sleep(5)`)
		request.Timeout = 150 * time.Millisecond
		id, err := service.Start(context.Background(), request)
		if err != nil {
			t.Fatal(err)
		}
		event := v31WaitTerminal(t, terminal, id)
		if event.State != string(core.RunTimedOut) || !core.IsKind(event.Err, core.ErrTimeout) {
			t.Fatalf("PG%d timeout terminal=%+v", major, event)
		}
		v31WaitFor(t, "timeout slot release", func() bool {
			_, _, active := service.ActiveRun()
			return !active
		})
		retry, err := service.Run(context.Background(), v31ExecRequest(target, `SELECT 44`))
		service.Close()
		if err != nil || retry.RunID == id || retry.Snapshot.Rows[0][0].Text != "44" {
			t.Fatalf("PG%d timeout retry=%+v err=%v", major, retry, err)
		}
		t.Logf("PG%d timeout_kind=timeout retry_value=44 retry_run=%s old_slot_released=true", major, retry.RunID)
	}
}

func testV31C3317(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := fixture.target(major, "postgres", v31AdminPassword)
		pool, err := New().OpenPool(context.Background(), target, secrets)
		if err != nil {
			t.Fatal(err)
		}
		baseline := pool.pool.Stat().TotalConns()
		first, err := pool.Conn(context.Background())
		if err != nil {
			pool.Close()
			t.Fatal(err)
		}
		var firstPID int
		if err := first.QueryRow(context.Background(), `SELECT pg_backend_pid()`).Scan(&firstPID); err != nil {
			first.Release()
			pool.Close()
			t.Fatal(err)
		}
		first.Release()
		second, err := pool.Conn(context.Background())
		if err != nil {
			pool.Close()
			t.Fatal(err)
		}
		var secondPID int
		if err := second.QueryRow(context.Background(), `SELECT pg_backend_pid()`).Scan(&secondPID); err != nil {
			second.Release()
			pool.Close()
			t.Fatal(err)
		}
		second.Release()
		v31WaitFor(t, "pool count returns to baseline", func() bool {
			return pool.pool.Stat().TotalConns() == baseline
		})
		beforeClose := pool.pool.Stat().TotalConns()
		pool.Close()
		if firstPID != secondPID || beforeClose != baseline || baseline == 0 {
			t.Fatalf("PG%d pool pids=%d,%d baseline=%d conns=%d", major, firstPID, secondPID, baseline, beforeClose)
		}
		t.Logf("PG%d first_pid=%d reused_pid=%d baseline=%d total_before_close=%d closed=true", major, firstPID, secondPID, baseline, beforeClose)
	}
}

func testV31C3318(t *testing.T, fixture *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		target, secrets := fixture.target(major, "postgres", v31AdminPassword)
		pool, err := New().OpenPool(context.Background(), target, secrets)
		if err != nil {
			t.Fatal(err)
		}
		baseline := pool.pool.Stat().TotalConns()
		conn, err := pool.Conn(context.Background())
		if err != nil {
			pool.Close()
			t.Fatal(err)
		}
		var oldPID int
		if err := conn.QueryRow(context.Background(), `SELECT pg_backend_pid()`).Scan(&oldPID); err != nil {
			conn.Release()
			pool.Close()
			t.Fatal(err)
		}
		if _, err := fixture.conn(t, major).Exec(context.Background(), `SELECT pg_catalog.pg_terminate_backend($1)`, oldPID); err != nil {
			conn.Release()
			pool.Close()
			t.Fatal(err)
		}
		conn.Release()
		var newPID int
		attempts := 0
		for attempts = 1; attempts <= 3; attempts++ {
			replacement, acquireErr := pool.Conn(context.Background())
			if acquireErr != nil {
				continue
			}
			queryErr := replacement.QueryRow(context.Background(), `SELECT pg_backend_pid()`).Scan(&newPID)
			replacement.Release()
			if queryErr == nil {
				break
			}
		}
		conns := pool.pool.Stat().TotalConns()
		pool.Close()
		if attempts > 3 || newPID == 0 || newPID == oldPID || conns == 0 || conns > baseline {
			t.Fatalf("PG%d disconnect old=%d new=%d attempts=%d baseline=%d conns=%d", major, oldPID, newPID, attempts, baseline, conns)
		}
		t.Logf("PG%d terminated_pid=%d recovered_pid=%d attempts=%d baseline=%d total_after=%d no_leak=true query=returned", major, oldPID, newPID, attempts, baseline, conns)
	}
}

func v31WaitTerminal(t *testing.T, events <-chan core.Event, id core.RunID) core.Event {
	t.Helper()
	select {
	case event := <-events:
		if event.ID != string(id) {
			t.Fatalf("terminal owner=%q want=%q", event.ID, id)
		}
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for run terminal")
		return core.Event{}
	}
}

func v31Nullable(value *string) string {
	if value == nil {
		return "none"
	}
	return *value
}
