package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

var livePoolFixtureSeq atomic.Uint64

func TestLiveMSSQLPoolDatabaseOwnership(t *testing.T) {
	if os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" || os.Getenv("OPSTOOL_MSSQL_ALLOW_FIXTURE") != "1" {
		t.Skip("set OPSTOOL_MSSQL_LIVE=1 and OPSTOOL_MSSQL_ALLOW_FIXTURE=1 to verify isolated database pool ownership")
	}
	target, secrets := liveMSSQLIdentity(t)
	target.Database = "master"
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dsn, err := ConnString(target, secrets)
	if err != nil {
		t.Fatal(err)
	}
	masterDB, err := sql.Open(driverName, dsn)
	if err != nil {
		t.Fatal(err)
	}
	masterDB.SetMaxOpenConns(1)
	if err := masterDB.PingContext(ctx); err != nil {
		masterDB.Close()
		t.Fatal(err)
	}

	closePools()
	adapter := New()
	var fixtures []string
	t.Cleanup(func() {
		adapter.Close()
		closePools()
		cleanupCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		for _, fixture := range fixtures {
			if _, err := masterDB.ExecContext(cleanupCtx, "ALTER DATABASE "+quoteIdent(fixture)+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE"); err != nil {
				t.Errorf("close fixture database %s: %v", fixture, err)
			}
			if _, err := masterDB.ExecContext(cleanupCtx, "DROP DATABASE "+quoteIdent(fixture)); err != nil {
				t.Errorf("drop fixture database %s: %v", fixture, err)
				continue
			}
			var remaining int
			if err := masterDB.QueryRowContext(cleanupCtx, "SELECT COUNT(*) FROM sys.databases WHERE name = @name", sql.Named("name", fixture)).Scan(&remaining); err != nil {
				t.Errorf("verify fixture database %s cleanup: %v", fixture, err)
			} else if remaining != 0 {
				t.Errorf("fixture database %s remained after cleanup", fixture)
			}
		}
		_ = masterDB.Close()
	})

	for i := 0; i < 2; i++ {
		fixture := fmt.Sprintf("opstool_pool_%d_%d_%d", os.Getpid(), time.Now().UnixNano(), livePoolFixtureSeq.Add(1))
		if _, err := masterDB.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(fixture)); err != nil {
			t.Fatalf("create isolated fixture database %s: %v", fixture, err)
		}
		fixtures = append(fixtures, fixture)
	}
	var version string
	if err := masterDB.QueryRowContext(ctx, "SELECT CAST(SERVERPROPERTY('ProductVersion') AS nvarchar(32))").Scan(&version); err != nil {
		t.Fatal(err)
	}

	firstKey := ""
	for i, fixture := range fixtures {
		target.Database = fixture
		key, err := poolKey(target, secrets)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstKey = key
		} else if key == firstKey {
			t.Fatal("different databases shared a pool identity")
		}
		snapshot, err := adapter.RunQuery(ctx, target, secrets, "SELECT DB_NAME() AS [database], SUSER_SNAME() AS [login]", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Rows) != 1 || snapshot.Rows[0][0].Text != fixture || snapshot.Rows[0][1].Text == "" {
			t.Fatalf("connection escaped target database %s: %+v", fixture, snapshot.Rows)
		}
	}
	if stats := poolSnapshot(); stats.Count != 2 || stats.Open != 2 || stats.Idle != 2 || stats.InUse != 0 {
		t.Fatalf("dual database pools: %+v", stats)
	}
	t.Logf("dual database pool stats: %+v", poolSnapshot())
	target.Database = fixtures[0]
	if _, err := adapter.RunQuery(ctx, target, secrets, "SELECT DB_NAME()", 10); err != nil {
		t.Fatal(err)
	}
	if stats := poolSnapshot(); stats.Count != 2 || stats.Open != 2 {
		t.Fatalf("same identity did not reuse its pool: %+v", stats)
	}
	adapter.Close()
	if stats := poolSnapshot(); stats.Count != 0 || stats.Open != 0 || stats.Idle != 0 || stats.InUse != 0 {
		t.Fatalf("close did not return live pool resources: %+v", stats)
	}
	t.Logf("pool stats after close: %+v", poolSnapshot())
	t.Logf("SQL Server %s: fixtures=%v dual-database isolation, same-identity reuse and close passed", version, fixtures)
}
