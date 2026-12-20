package oracle

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestOracleTraceGuardAndCleanup(t *testing.T) {
	for _, tc := range []struct {
		name, initial      string
		enableErr, stopErr bool
		starts, stops      int
		wantErr            bool
	}{
		{"already on", "ENABLED", false, false, 0, 0, true}, {"stale", "", false, false, 0, 0, true},
		{"denied", "DISABLED", true, false, 1, 0, true}, {"stop", "DISABLED", false, false, 1, 1, false}, {"cleanup failed", "DISABLED", false, true, 1, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			status := tc.initial
			starts, stops := 0, 0
			state := func(c context.Context) (string, string, error) {
				if c.Err() != nil {
					t.Fatal("cleanup reused cancelled context")
				}
				if status == "" {
					return "", "", sql.ErrNoRows
				}
				return status, "db.trc", nil
			}
			exec := func(c context.Context, on bool) error {
				if on {
					starts++
					if tc.enableErr {
						return errors.New("ORA-01031")
					}
					status = "ENABLED"
				} else {
					stops++
					if tc.stopErr {
						return errors.New("offline")
					}
					status = "DISABLED"
				}
				return nil
			}
			err := runSessionTrace(ctx, ctx, state, exec, func(path string) {
				if path != "db.trc" {
					t.Fatal(path)
				}
				cancel()
			})
			if (err != nil) != tc.wantErr || starts != tc.starts || stops != tc.stops {
				t.Fatalf("got starts=%d stops=%d err=%v", starts, stops, err)
			}
		})
	}
	if err := New().CaptureOracleSession(context.Background(), core.Target{ReadOnly: true}, nil, 1, 2, 3, func(string) {}); err == nil {
		t.Fatal("read-only trace allowed")
	}
}

// The ordinary read-only live suite must never turn on server tracing.
// This additional opt-in only traces the dedicated connection created below.
func TestLiveOracleDedicatedTrace(t *testing.T) {
	if os.Getenv("OPSTOOL_ORACLE_TRACE_LIVE") != "1" {
		t.Skip("explicit OPSTOOL_ORACLE_TRACE_LIVE=1 required")
	}
	target, secrets := liveOracleIdentity(t)
	target.ReadOnly = false
	a, db := liveOracleAdapter(t, target, secrets)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	victim, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer victim.Close()
	var inst, sid, serial int64
	err = victim.QueryRowContext(ctx, "SELECT TO_NUMBER(SYS_CONTEXT('USERENV','INSTANCE')),sid,serial# FROM v$session WHERE sid=TO_NUMBER(SYS_CONTEXT('USERENV','SID')) AND server='DEDICATED' AND sql_trace='DISABLED'").Scan(&inst, &sid, &serial)
	if err != nil {
		t.Fatal(err)
	}
	run, stop := context.WithCancel(ctx)
	defer stop()
	var path, status string
	var probeErr error
	err = a.CaptureOracleSession(run, target, secrets, inst, sid, serial, func(p string) {
		path = p
		probeErr = victim.QueryRowContext(ctx, "SELECT sql_trace FROM v$session WHERE sid=TO_NUMBER(SYS_CONTEXT('USERENV','SID'))").Scan(&status)
		stop()
	})
	if err != nil || probeErr != nil || path == "" || status != "ENABLED" {
		t.Fatalf("trace start or cleanup failed: %v %v status=%s", err, probeErr, status)
	}
	err = victim.QueryRowContext(ctx, "SELECT sql_trace FROM v$session WHERE sid=TO_NUMBER(SYS_CONTEXT('USERENV','SID'))").Scan(&status)
	if err != nil || status != "DISABLED" {
		t.Fatalf("trace left running: %s %v", status, err)
	}
}
