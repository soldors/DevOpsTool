package mssql

import (
	"context"
	"os"
	"testing"
	"time"

	"opstool/internal/core"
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
