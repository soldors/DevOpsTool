package mssql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"opstool/internal/core"
)

func installExplainConnector(t *testing.T, connector *previewConnector) {
	t.Helper()
	installPoolOpener(t, func(string) (*sql.DB, error) { return sql.OpenDB(connector), nil })
}

func TestExplainCleansPlanBeforeReusingConnection(t *testing.T) {
	connector := &previewConnector{planValues: [][]driver.Value{{"plan line"}},
		columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{{int64(1)}}}
	connector.execHook = func(ctx context.Context, query string) {
		if query == "SET SHOWPLAN_TEXT OFF" {
			if ctx.Err() != nil {
				t.Fatalf("cleanup inherited canceled execution context: %v", ctx.Err())
			}
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > planCleanupTimeout {
				t.Fatalf("cleanup context was not independently bounded: deadline=%v ok=%v", deadline, ok)
			}
		}
	}
	installExplainConnector(t, connector)
	adapter := New()
	target := poolTarget("demo")
	secrets := core.Secrets{"password": "p"}
	snapshot, err := adapter.Explain(context.Background(), target, secrets, "SELECT [id]")
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Rows) != 1 || snapshot.Rows[0][0].Text != "plan line" || snapshot.Rows[0][0].Value != "plan line" || snapshot.ReadRows != 1 || snapshot.Truncated {
		t.Fatalf("plan snapshot: %+v", snapshot)
	}
	if len(connector.execs) != 2 || connector.execs[0] != "SET SHOWPLAN_TEXT ON" || connector.execs[1] != "SET SHOWPLAN_TEXT OFF" {
		t.Fatalf("plan session cleanup order: %q", connector.execs)
	}
	if _, err := adapter.RunQuery(context.Background(), target, secrets, "SELECT [id]", 10); err != nil {
		t.Fatal(err)
	}
	if connector.connects != 1 || connector.closed != 0 {
		t.Fatalf("confirmed cleanup did not reuse the connection: connects=%d closed=%d", connector.connects, connector.closed)
	}
}

func TestExplainCancellationAndTimeoutAllowFollowingSelect(t *testing.T) {
	for _, tt := range []struct {
		name    string
		timeout bool
		kind    core.ErrorKind
	}{
		{name: "cancel", kind: core.ErrCanceled},
		{name: "timeout", timeout: true, kind: core.ErrTimeout},
	} {
		t.Run(tt.name, func(t *testing.T) {
			started := make(chan struct{})
			connector := &previewConnector{planWait: true, onPlanQuery: func() { close(started) },
				columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{{int64(1)}}}
			installExplainConnector(t, connector)
			adapter := New()
			target := poolTarget("demo")
			secrets := core.Secrets{"password": "p"}
			ctx, cancel := context.WithCancel(context.Background())
			if tt.timeout {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), 20*time.Millisecond)
			}
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := adapter.Explain(ctx, target, secrets, "SELECT [id]")
				done <- err
			}()
			<-started
			if !tt.timeout {
				cancel()
			}
			if err := <-done; !core.IsKind(err, tt.kind) {
				t.Fatalf("plan interruption kind=%v want=%v: %v", core.KindOf(err), tt.kind, err)
			}
			if len(connector.execs) != 2 || connector.execs[1] != "SET SHOWPLAN_TEXT OFF" {
				t.Fatalf("canceled plan was not cleaned: %q", connector.execs)
			}
			connector.planWait = false
			snapshot, err := adapter.RunQuery(context.Background(), target, secrets, "SELECT [id]", 10)
			if err != nil || snapshot.ReadRows != 1 {
				t.Fatalf("normal SELECT after plan interruption: snapshot=%+v err=%v", snapshot, err)
			}
			if connector.connects != 1 {
				t.Fatalf("confirmed cleanup did not reuse the plan connection: connects=%d", connector.connects)
			}
		})
	}
}

func TestExplainDiscardsConnectionWhenStateIsUncertain(t *testing.T) {
	for _, tt := range []struct {
		name       string
		enableErr  error
		cleanupErr error
		planErr    error
		want       core.ErrorKind
	}{
		{name: "enable", enableErr: errors.New("enable failed"), want: core.ErrInternal},
		{name: "cleanup", cleanupErr: context.DeadlineExceeded, want: core.ErrTimeout},
		{name: "disconnect", planErr: errors.New("tcp connection reset"), cleanupErr: errors.New("cleanup disconnect"), want: core.ErrAddress},
	} {
		t.Run(tt.name, func(t *testing.T) {
			connector := &previewConnector{enableErr: tt.enableErr, cleanupErr: tt.cleanupErr, queryErr: tt.planErr,
				columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{{int64(1)}}}
			installExplainConnector(t, connector)
			adapter := New()
			target := poolTarget("demo")
			secrets := core.Secrets{"password": "p"}
			if _, err := adapter.Explain(context.Background(), target, secrets, "SELECT [id]"); !core.IsKind(err, tt.want) {
				t.Fatalf("uncertain plan state kind=%v want=%v: %v", core.KindOf(err), tt.want, err)
			}
			if connector.closed == 0 {
				t.Fatal("uncertain plan connection was returned to the pool")
			}
			connector.queryErr = nil
			connector.cleanupErr = nil
			connector.enableErr = nil
			if _, err := adapter.RunQuery(context.Background(), target, secrets, "SELECT [id]", 10); err != nil {
				t.Fatal(err)
			}
			if connector.connects != 2 {
				t.Fatalf("following SELECT did not replace the discarded connection: connects=%d", connector.connects)
			}
		})
	}
}

func TestExplainHandlesScanAndStreamFailures(t *testing.T) {
	t.Run("scan", func(t *testing.T) {
		connector := &previewConnector{planValues: [][]driver.Value{{struct{}{}}},
			columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{{int64(1)}}}
		installExplainConnector(t, connector)
		adapter := New()
		target := poolTarget("demo")
		secrets := core.Secrets{"password": "p"}
		if _, err := adapter.Explain(context.Background(), target, secrets, "SELECT [id]"); err == nil {
			t.Fatal("plan scan failure was ignored")
		}
		if len(connector.execs) != 2 || connector.execs[1] != "SET SHOWPLAN_TEXT OFF" || connector.closed != 0 {
			t.Fatalf("local scan failure cleanup/reuse: execs=%q closed=%d", connector.execs, connector.closed)
		}
		if _, err := adapter.RunQuery(context.Background(), target, secrets, "SELECT [id]", 10); err != nil || connector.connects != 1 {
			t.Fatalf("SELECT after local scan failure: connects=%d err=%v", connector.connects, err)
		}
	})
	t.Run("stream", func(t *testing.T) {
		connector := &previewConnector{planValues: [][]driver.Value{{"partial"}}, planRowsErr: errors.New("tcp connection reset"),
			columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{{int64(1)}}}
		installExplainConnector(t, connector)
		adapter := New()
		target := poolTarget("demo")
		secrets := core.Secrets{"password": "p"}
		if _, err := adapter.Explain(context.Background(), target, secrets, "SELECT [id]"); !core.IsKind(err, core.ErrAddress) {
			t.Fatalf("plan stream failure: %v", err)
		}
		if connector.closed == 0 || len(connector.execs) != 2 {
			t.Fatalf("broken plan connection cleanup: closed=%d execs=%q", connector.closed, connector.execs)
		}
	})
}

func TestExplainPlanBudgets(t *testing.T) {
	t.Run("rows", func(t *testing.T) {
		values := make([][]driver.Value, maxPlanRows+1)
		for i := range values {
			values[i] = []driver.Value{fmt.Sprintf("line %d", i)}
		}
		connector := &previewConnector{planValues: values}
		installExplainConnector(t, connector)
		snapshot, err := New().Explain(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT [id]")
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.ReadRows != maxPlanRows || len(snapshot.Rows) != maxPlanRows || !snapshot.Truncated || !strings.Contains(snapshot.Notice, "行数上限") || strings.Contains(snapshot.Notice, "字节保留上限") {
			t.Fatalf("plan row budget: rows=%d truncated=%v notice=%q", snapshot.ReadRows, snapshot.Truncated, snapshot.Notice)
		}
	})
	t.Run("bytes", func(t *testing.T) {
		connector := &previewConnector{planValues: [][]driver.Value{{strings.Repeat("中", maxPlanBytes/3+1)}},
			columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{{int64(1)}}}
		installExplainConnector(t, connector)
		adapter := New()
		target := poolTarget("demo")
		secrets := core.Secrets{"password": "p"}
		snapshot, err := adapter.Explain(context.Background(), target, secrets, "SELECT [id]")
		if err != nil {
			t.Fatal(err)
		}
		retained := len(snapshot.Rows[0][0].Text)
		if retained > maxPlanBytes || maxPlanBytes-retained >= utf8.UTFMax || !utf8.ValidString(snapshot.Rows[0][0].Text) || !snapshot.Truncated {
			t.Fatalf("plan Unicode byte budget: retained=%d truncated=%v notice=%q", retained, snapshot.Truncated, snapshot.Notice)
		}
		if strings.Contains(snapshot.Notice, "行数上限") || !strings.Contains(snapshot.Notice, "字节保留上限") || !strings.Contains(snapshot.Notice, fmt.Sprintf("实际保留 %d 字节、%d 行", retained, snapshot.ReadRows)) {
			t.Fatalf("plan byte truncation reason: retained=%d rows=%d notice=%q", retained, snapshot.ReadRows, snapshot.Notice)
		}
		if len(connector.execs) != 2 || connector.execs[1] != "SET SHOWPLAN_TEXT OFF" {
			t.Fatalf("byte-truncated plan cleanup: %q", connector.execs)
		}
		if _, err := adapter.RunQuery(context.Background(), target, secrets, "SELECT [id]", 10); err != nil {
			t.Fatalf("SELECT after byte-truncated plan: %v", err)
		}
		if connector.connects != 1 || connector.closed != 0 {
			t.Fatalf("byte-truncated plan connection reuse: connects=%d closed=%d", connector.connects, connector.closed)
		}
	})
	t.Run("exact bytes", func(t *testing.T) {
		connector := &previewConnector{planValues: [][]driver.Value{{strings.Repeat("x", maxPlanBytes)}}}
		installExplainConnector(t, connector)
		snapshot, err := New().Explain(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT [id]")
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Truncated || snapshot.ReadRows != 1 || len(snapshot.Rows[0][0].Text) != maxPlanBytes {
			t.Fatalf("exact plan byte limit was reported as truncated: rows=%d bytes=%d truncated=%v", snapshot.ReadRows, len(snapshot.Rows[0][0].Text), snapshot.Truncated)
		}
	})
	t.Run("extra row after exact bytes", func(t *testing.T) {
		connector := &previewConnector{planValues: [][]driver.Value{{strings.Repeat("x", maxPlanBytes)}, {"extra"}}}
		installExplainConnector(t, connector)
		snapshot, err := New().Explain(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT [id]")
		if err != nil {
			t.Fatal(err)
		}
		if !snapshot.Truncated || snapshot.ReadRows != 1 || len(snapshot.Rows) != 1 || len(snapshot.Rows[0][0].Text) != maxPlanBytes {
			t.Fatalf("extra plan row after exact bytes: rows=%d len=%d bytes=%d truncated=%v", snapshot.ReadRows, len(snapshot.Rows), len(snapshot.Rows[0][0].Text), snapshot.Truncated)
		}
		if strings.Contains(snapshot.Notice, "行数上限") || !strings.Contains(snapshot.Notice, fmt.Sprintf("实际保留 %d 字节、1 行", maxPlanBytes)) {
			t.Fatalf("extra-row byte truncation reason: %q", snapshot.Notice)
		}
	})
	t.Run("exact", func(t *testing.T) {
		values := make([][]driver.Value, maxPlanRows)
		for i := range values {
			values[i] = []driver.Value{"x"}
		}
		connector := &previewConnector{planValues: values}
		installExplainConnector(t, connector)
		snapshot, err := New().Explain(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "SELECT [id]")
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Truncated || snapshot.ReadRows != maxPlanRows {
			t.Fatalf("exact plan row limit was reported as truncated: %+v", snapshot)
		}
	})
}

func TestExplainRejectsWritesBeforeConnecting(t *testing.T) {
	connector := &previewConnector{}
	installExplainConnector(t, connector)
	if _, err := New().Explain(context.Background(), poolTarget("demo"), core.Secrets{"password": "p"}, "DELETE FROM [dbo].[fixture]"); !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("plan write rejection: %v", err)
	}
	if connector.connects != 0 {
		t.Fatalf("rejected plan opened %d connections", connector.connects)
	}
}
