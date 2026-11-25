//go:build live && windows

package postgres

import (
	"context"
	"reflect"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/exec"
)

type v33StaticResolver struct{ secrets core.Secrets }

func (r v33StaticResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return r.secrets, nil
}

func TestV33C3561LifecycleMatrix(t *testing.T) {
	pg := newV33PG(t, 16)
	cases := []struct {
		round     string
		sql       string
		state     core.RunState
		rows      int
		timeout   time.Duration
		cancel    bool
		wantError core.ErrorKind
	}{
		{round: "C3561", sql: `SELECT 42 AS answer`, state: core.RunSucceeded, rows: 1},
		{round: "C3562", sql: `SELECT 42 AS answer WHERE false`, state: core.RunSucceeded, rows: 0},
		{round: "C3563", sql: `SELECT * FROM mixed.missing_relation`, state: core.RunFailed, wantError: core.ErrInternal},
		{round: "C3564", sql: `SELECT pg_sleep(2)`, state: core.RunCanceled, cancel: true, wantError: core.ErrCanceled},
		{round: "C3565", sql: `SELECT pg_sleep(2)`, state: core.RunTimedOut, timeout: 100 * time.Millisecond, wantError: core.ErrTimeout},
	}
	for _, tc := range cases {
		t.Run(tc.round, func(t *testing.T) {
			target, secrets := pg.target()
			target.CredentialRef = core.CredentialRef("credential-" + tc.round)
			dispatcher := core.NewDispatcher()
			service := exec.NewService(dispatcher, v33StaticResolver{secrets: secrets})
			service.RegisterRunner(core.DriverPostgres, New())
			t.Cleanup(service.Close)
			stream := make(chan core.Event, 16)
			dispatcher.Subscribe(func(ev core.Event) { stream <- ev })
			id, err := service.Start(context.Background(), exec.Request{
				SessionID: core.SessionID("session-" + tc.round), Generation: 7,
				Target: target, SQL: tc.sql, Preview: 10, Timeout: tc.timeout,
			})
			if err != nil {
				t.Fatal(err)
			}
			var events []core.Event
			deadline := time.After(5 * time.Second)
			for {
				select {
				case ev := <-stream:
					if ev.ID != string(id) {
						t.Fatalf("unrelated UI event: %+v", ev)
					}
					events = append(events, ev)
					if ev.State == string(core.RunRunning) && tc.cancel {
						service.Cancel(id)
					}
					if core.RunState(ev.State).Terminal() {
						v33AssertLifecycleEvents(t, events, id, tc.state, tc.wantError)
						if tc.state == core.RunSucceeded {
							result, ok := events[len(events)-1].Payload.(*exec.Result)
							if !ok || result.RunID != id || result.Snapshot.RunID != id || len(result.Snapshot.Rows) != tc.rows {
								t.Fatalf("success payload=%+v events=%+v", result, events)
							}
							if result.Snapshot.Target != target || result.Snapshot.SQL != tc.sql || result.Snapshot.Permission != core.PermissionReadOnly {
								t.Fatalf("snapshot identity=%+v", result.Snapshot)
							}
						}
						if tc.cancel || tc.timeout > 0 {
							v33AssertNoSleepingBackend(t, pg)
						}
						return
					}
				case <-deadline:
					t.Fatalf("missing terminal UI event: %+v", events)
				}
			}
		})
	}
}

func v33AssertLifecycleEvents(t *testing.T, events []core.Event, id core.RunID, terminal core.RunState, kind core.ErrorKind) {
	t.Helper()
	want := []string{string(core.RunConnecting), string(core.RunRunning)}
	if terminal == core.RunCanceled {
		want = append(want, string(core.RunCancelRequested))
	}
	want = append(want, string(terminal))
	got := make([]string, len(events))
	for i, ev := range events {
		got[i] = ev.State
		if ev.Seq != uint64(i+1) || ev.ID != string(id) || ev.SessionID == "" || ev.Generation != 7 || ev.Kind != core.EventRun {
			t.Fatalf("invalid UI event identity at %d: %+v", i, ev)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("UI state sequence got=%v want=%v", got, want)
	}
	last := events[len(events)-1]
	if kind != "" && (last.Err == nil || last.Err.Kind != kind) {
		t.Fatalf("terminal error=%+v want kind=%q", last.Err, kind)
	}
	if kind == "" && last.Err != nil {
		t.Fatalf("successful terminal carried error: %v", last.Err)
	}
}

func v33AssertNoSleepingBackend(t *testing.T, pg *v33PG) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		var count int
		err := pg.conn.QueryRow(context.Background(), `SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE usename = $1 AND state = 'active' AND query LIKE 'SELECT pg_sleep%'`, v33ROUser).Scan(&count)
		if err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server still has %d sleeping backends", count)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
