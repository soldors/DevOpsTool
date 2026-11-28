package mssql

import (
	"context"
	"os"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/exec"
)

func TestLiveMSSQLReadOnlyQuery(t *testing.T) {
	if os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" {
		t.Skip("set OPSTOOL_MSSQL_LIVE=1 and authorized OPSTOOL_MSSQL_HOST/USER/PASSWORD/DB to run read-only query checks")
	}
	target, secrets := liveMSSQLIdentity(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	adapter := New()
	query := "SELECT CAST(1 AS bigint) AS [id], N'中文' AS [label]"
	reports := 0
	snapshot, err := adapter.RunQueryWithProgress(ctx, target, secrets, query, 10, func(rows int, truncated bool) {
		reports++
		if rows != 1 || truncated {
			t.Fatalf("first-row progress=(%d,%v)", rows, truncated)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.SQL != query || snapshot.Permission != core.PermissionReadOnly || snapshot.ReadRows != 1 || len(snapshot.Rows) != 1 {
		t.Fatalf("read-only text query snapshot: %+v", snapshot)
	}
	if snapshot.Rows[0][0].Text != "1" || snapshot.Rows[0][1].Text != "中文" || reports != 1 {
		t.Fatalf("read-only text query values/progress changed: rows=%+v reports=%d", snapshot.Rows, reports)
	}
	if _, err := adapter.RunQuery(ctx, target, secrets, "CREATE TABLE [dbo].[opstool_forbidden] ([id] int)", 10); !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("text write rejection: %v", err)
	}
	t.Log("read-only text query, first-row progress and write rejection passed")
}

func TestLiveMSSQLCancelAfterFirstRowThenRetry(t *testing.T) {
	if os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" {
		t.Skip("set OPSTOOL_MSSQL_LIVE=1 and an authorized MSSQL identity to run live cancellation retry checks")
	}
	target, secrets := liveMSSQLIdentity(t)
	closePools()
	adapter := New()
	query := "SELECT CAST(1 AS bigint) AS [id], N'中文' AS [label]"
	ctx, cancel := context.WithCancel(context.Background())
	reports := 0
	snapshot, err := adapter.RunQueryWithProgress(ctx, target, secrets, query, 10, func(rows int, truncated bool) {
		reports++
		if rows != 1 || truncated {
			t.Fatalf("first-row progress=(%d,%v)", rows, truncated)
		}
		cancel()
	})
	cancel()
	if snapshot != nil || !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("live caller cancellation: snapshot=%+v err=%v", snapshot, err)
	}
	if reports != 1 {
		t.Fatalf("live first-row progress reports=%d", reports)
	}
	retryCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	retry, err := adapter.RunQuery(retryCtx, target, secrets, query, 10)
	if err != nil {
		t.Fatalf("live SELECT after cancellation: %v", err)
	}
	if retry.ReadRows != 1 || retry.Rows[0][0].Text != "1" || retry.Rows[0][1].Text != "中文" {
		t.Fatalf("live retry snapshot: %+v", retry)
	}
	adapter.Close()
	if stats := poolSnapshot(); stats.Count != 0 || stats.Open != 0 || stats.Idle != 0 || stats.InUse != 0 {
		t.Fatalf("live cancellation/retry resources after close: %+v", stats)
	}
	t.Log("live caller cancellation after first row, retry and close passed")
}

func TestLiveMSSQLExplainThenSelect(t *testing.T) {
	if os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" {
		t.Skip("set OPSTOOL_MSSQL_LIVE=1 and an authorized MSSQL identity to run live plan cleanup checks")
	}
	target, secrets := liveMSSQLIdentity(t)
	target.CredentialRef = "live-mssql-explain"
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	closePools()
	adapter := New()
	service := exec.NewService(core.NewDispatcher(), liveMSSQLSecretResolver{secrets: secrets})
	service.RegisterRunner(core.DriverMSSQL, adapter)
	defer service.Close()
	query := "SELECT CAST(1 AS bigint) AS [id], N'中文' AS [label]"
	plan, err := service.Explain(ctx, target, query)
	if err != nil {
		t.Fatal(err)
	}
	if plan.RunID == "" || plan.Target != target || plan.SQL != query || plan.Permission != core.PermissionReadOnly || plan.ReadRows == 0 {
		t.Fatalf("live plan ownership/result: %+v", plan)
	}
	result, err := service.Run(ctx, exec.Request{SessionID: "live-mssql-explain", Generation: 1,
		Target: target, SQL: query, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if result.Snapshot.RunID != result.RunID || result.Snapshot.Target != target || result.Snapshot.ReadRows != 1 {
		t.Fatalf("normal SELECT after plan: %+v", result)
	}
	service.Close()
	if stats := poolSnapshot(); stats.Count != 0 || stats.Open != 0 || stats.Idle != 0 || stats.InUse != 0 {
		t.Fatalf("live plan/query resources after close: %+v", stats)
	}
	t.Logf("live plan rows=%d truncated=%v; following SELECT and close passed", plan.ReadRows, plan.Truncated)
}
