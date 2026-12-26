package smoke

// Opt-in, disposable-database smoke matrix for the four database adapters.
// Every subtest is skipped unless the matching OPSTOOL_*_LIVE environment
// variable is exactly "1". The default offline go test run never dials out.

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/mysql"
	"opstool/internal/adapters/oracle"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
)

type smokeDB interface {
	Ping(context.Context, core.Target, core.Secrets) (core.ServerInfo, error)
	RunQuery(context.Context, core.Target, core.Secrets, string, int) (*core.ResultSnapshot, error)
}

type smokeDBTarget struct {
	db      smokeDB
	target  core.Target
	secrets core.Secrets
	cleanup func()
}

func smokeDBEnv(t *testing.T, key string) string {
	t.Helper()
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		t.Skipf("%s is required for this opt-in DB smoke", key)
	}
	return v
}

func smokeDBPort(t *testing.T, key string, fallback int) int {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 65535 {
		t.Fatalf("%s is not a valid port: %q", key, raw)
	}
	return n
}

func smokeDBRun(t *testing.T, name, query string, tc func(*testing.T) smokeDBTarget) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		e := tc(t)
		defer e.cleanup()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		info, err := e.db.Ping(ctx, e.target, e.secrets)
		if err != nil {
			t.Fatalf("Ping: %v", err)
		}
		t.Logf("Ping ok: version=%q permission=%s tls=%v", info.Version, info.Permission, info.TLSUsed)
		snap, err := e.db.RunQuery(ctx, e.target, e.secrets, query, 10)
		if err != nil {
			t.Fatalf("read-only query %q: %v", query, err)
		}
		if snap == nil || len(snap.Rows) == 0 || snap.Permission != core.PermissionReadOnly {
			t.Fatalf("read-only snapshot: %+v", snap)
		}
		if _, err := e.db.RunQuery(ctx, e.target, e.secrets, smokeDBWriteSQL(name), 10); !core.IsKind(err, core.ErrPermission) {
			t.Fatalf("write must be rejected as ErrPermission, got %v", err)
		}
	})
}

func smokeDBWriteSQL(name string) string {
	switch name {
	case "mssql":
		return "CREATE TABLE [dbo].[opstool_smoke_forbidden] ([id] int)"
	case "oracle":
		return "UPDATE DUAL SET DUMMY='X'"
	case "mysql":
		return "UPDATE mysql.user SET host=host"
	default:
		return "CREATE TABLE IF NOT EXISTS opstool_smoke_forbidden(id int)"
	}
}

func TestSmokeDBReadOnlyPermissionMatrix(t *testing.T) {
	if os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" && os.Getenv("OPSTOOL_ORACLE_LIVE") != "1" &&
		os.Getenv("OPSTOOL_MYSQL_LIVE") != "1" && os.Getenv("OPSTOOL_PG_LIVE") != "1" {
		t.Skip("set one of OPSTOOL_{MSSQL,ORACLE,MYSQL,PG}_LIVE=1 plus its host/user/password variables")
	}

	smokeDBRun(t, "mssql", "SELECT CAST(1 AS bigint) AS id, N'中文' AS label", func(t *testing.T) smokeDBTarget {
		if os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" {
			t.Skip("OPSTOOL_MSSQL_LIVE!=1")
		}
		user := smokeDBEnv(t, "OPSTOOL_MSSQL_USER")
		password := os.Getenv("OPSTOOL_MSSQL_PASSWORD")
		if password == "" {
			t.Skip("OPSTOOL_MSSQL_PASSWORD is required for the opt-in smoke")
		}
		a := mssql.New()
		return smokeDBTarget{a, core.Target{AssetID: "smoke-mssql", Driver: core.DriverMSSQL,
			Host: smokeDBEnv(t, "OPSTOOL_MSSQL_HOST"), Port: smokeDBPort(t, "OPSTOOL_MSSQL_PORT", 1433),
			Database: smokeDBEnv(t, "OPSTOOL_MSSQL_DB"), ConnectUser: user, ReadOnly: true},
			core.Secrets{"username": user, "password": password}, func() { a.Close() }}
	})

	smokeDBRun(t, "oracle", "SELECT 1 FROM DUAL", func(t *testing.T) smokeDBTarget {
		if os.Getenv("OPSTOOL_ORACLE_LIVE") != "1" {
			t.Skip("OPSTOOL_ORACLE_LIVE!=1")
		}
		user := smokeDBEnv(t, "OPSTOOL_ORACLE_USER")
		password := smokeDBEnv(t, "OPSTOOL_ORACLE_PASSWORD")
		a := oracle.New()
		return smokeDBTarget{a, core.Target{AssetID: "smoke-oracle", Driver: core.DriverOracle,
			Host: smokeDBEnv(t, "OPSTOOL_ORACLE_HOST"), Port: smokeDBPort(t, "OPSTOOL_ORACLE_PORT", 1521),
			Database: smokeDBEnv(t, "OPSTOOL_ORACLE_SERVICE"), ConnectUser: user, ReadOnly: true,
			Schema: strings.TrimSpace(os.Getenv("OPSTOOL_ORACLE_SCHEMA"))},
			core.Secrets{"username": user, "password": password}, func() { a.CloseAll() }}
	})

	smokeDBRun(t, "mysql", "SELECT 1", func(t *testing.T) smokeDBTarget {
		if os.Getenv("OPSTOOL_MYSQL_LIVE") != "1" {
			t.Skip("OPSTOOL_MYSQL_LIVE!=1")
		}
		user := smokeDBEnv(t, "OPSTOOL_MYSQL_USER")
		password := os.Getenv("OPSTOOL_MYSQL_PASSWORD")
		a := mysql.New()
		return smokeDBTarget{a, core.Target{AssetID: "smoke-mysql", Driver: core.DriverMySQL,
			Host: smokeDBEnv(t, "OPSTOOL_MYSQL_HOST"), Port: smokeDBPort(t, "OPSTOOL_MYSQL_PORT", 3306),
			Database: smokeDBEnv(t, "OPSTOOL_MYSQL_DB"), ConnectUser: user, ReadOnly: true},
			core.Secrets{"username": user, "password": password}, func() { a.CloseAll() }}
	})

	smokeDBRun(t, "postgres", "SELECT 1", func(t *testing.T) smokeDBTarget {
		if os.Getenv("OPSTOOL_PG_LIVE") != "1" {
			t.Skip("OPSTOOL_PG_LIVE!=1")
		}
		a := postgres.New()
		return smokeDBTarget{a, core.Target{AssetID: "smoke-postgres", Driver: core.DriverPostgres,
			Host: smokeDBEnv(t, "OPSTOOL_PG_HOST"), Port: smokeDBPort(t, "OPSTOOL_PG_PORT", 5432),
			Database: os.Getenv("OPSTOOL_PG_DB"), ConnectUser: os.Getenv("OPSTOOL_PG_USER"), ReadOnly: true},
			core.Secrets{"username": os.Getenv("OPSTOOL_PG_USER"), "password": os.Getenv("OPSTOOL_PG_PASS")},
			func() { _ = a.Close(context.Background()) }}
	})
}
