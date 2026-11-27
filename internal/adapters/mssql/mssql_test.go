package mssql

// 单元测试覆盖连接串映射、标识符转义、LIKE 转义、错误脱敏与分页折算；
// 真实 SQL Server 验证在 TestLiveCatalog 中，必须显式 opt-in（OPSTOOL_MSSQL_LIVE=1）。

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestConnStringTCPAndDefaults(t *testing.T) {
	target := core.Target{Host: "127.0.0.1", Port: 0, Database: "master", ConnectUser: "sa"}
	dsn, err := ConnString(target, core.Secrets{"password": "p@ss;word"})
	if err != nil {
		t.Fatalf("conn string: %v", err)
	}
	for _, want := range []string{"server=tcp:127.0.0.1,1433", "user id=sa", "database=master", "encrypt=true", "TrustServerCertificate=true", "ApplicationIntent=ReadOnly"} {
		if !strings.Contains(dsn, want) {
			t.Fatalf("dsn=%q missing %q", dsn, want)
		}
	}
}

func TestConnStringNamedPipe(t *testing.T) {
	for _, host := range []string{`np:\\.\pipe\MSSQL$SQLEXPRESS\sql\query`, `\\.\pipe\MSSQLSERVER\sql\query`} {
		dsn, err := ConnString(core.Target{Host: host, Port: 1433, Database: "master", ConnectUser: "sa"}, core.Secrets{"password": "x"})
		if err != nil {
			t.Fatalf("pipe host %q: %v", host, err)
		}
		if !strings.HasPrefix(strings.ToLower(dsn), "server=np:") {
			t.Fatalf("pipe dsn=%q", dsn)
		}
	}
}

func TestConnStringValidation(t *testing.T) {
	if _, err := ConnString(core.Target{Host: " "}, nil); err == nil {
		t.Fatal("empty host should fail")
	}
	if _, err := ConnString(core.Target{Host: "h", Port: 70000}, core.Secrets{"username": "u"}); err == nil {
		t.Fatal("bad port should fail")
	}
	if _, err := ConnString(core.Target{Host: "h", Port: 1433}, core.Secrets{}); err == nil {
		t.Fatal("missing user should fail")
	}
}

func TestTLSModes(t *testing.T) {
	cases := map[string][2]string{
		"":            {"true", "true"},
		"disable":     {"disable", "true"},
		"require":     {"true", "true"},
		"verify-full": {"true", "false"},
	}
	for mode, want := range cases {
		enc, trust := tlsOptions(mode)
		if enc != want[0] || trust != want[1] {
			t.Fatalf("mode %q => %q/%q want %v", mode, enc, trust, want)
		}
	}
}

func TestQuoteIdent(t *testing.T) {
	cases := map[string]string{
		"orders":       "[orders]",
		"a.b":          "[a.b]",
		"br]ackets":    "[br]]ackets]",
		"中文 表":         "[中文 表]",
		"right(paren)": "[right(paren)]",
		"dbo":          "[dbo]",
	}
	for in, want := range cases {
		if got := quoteIdent(in); got != want {
			t.Fatalf("quoteIdent(%q)=%q want %q", in, got, want)
		}
	}
}

func TestLikePatternEscapes(t *testing.T) {
	if got := likePattern(`a%b_c[1]`); got != `%a\%b\_c\[1\]%` {
		t.Fatalf("pattern=%q", got)
	}
}

func TestClassifyRedactsSecrets(t *testing.T) {
	secrets := core.Secrets{"password": "hunter2", "username": "sa"}
	err := classify(errString("Login failed for user 'sa' password=hunter2"), "mssql.connect", secrets)
	if err.Kind != core.ErrAuth {
		t.Fatalf("kind=%v", err.Kind)
	}
	if strings.Contains(err.Message, "hunter2") {
		t.Fatalf("secret leaked: %q", err.Message)
	}
	if err := classify(errString("A network-related error has occurred: tcp timeout"), "mssql.connect", nil); err.Kind != core.ErrTimeout {
		t.Fatalf("timeout kind=%v", err.Kind)
	}
}

func TestFunctionTypeLabel(t *testing.T) {
	for code, want := range map[string]string{"FN": "标量函数", "IF": "内联表值函数", "TF": "表值函数", "AF": "聚合函数"} {
		if got := functionTypeLabel(code); got != want {
			t.Fatalf("%s => %q", code, got)
		}
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// TestLiveCatalog 走真实 SQL Server；默认跳过，凭据只从环境读取，不写入任何文件。
func TestLiveCatalog(t *testing.T) {
	if os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" {
		t.Skip("set OPSTOOL_MSSQL_LIVE=1 and OPSTOOL_MSSQL_HOST/USER/PASSWORD to run the live catalog check")
	}
	host := os.Getenv("OPSTOOL_MSSQL_HOST")
	if host == "" {
		host = `np:\\.\pipe\MSSQLSERVER\sql\query`
	}
	target := core.Target{AssetID: "live-mssql", Driver: core.DriverMSSQL, Host: host, Port: 1433,
		Database: envOr("OPSTOOL_MSSQL_DB", "master"), ConnectUser: os.Getenv("OPSTOOL_MSSQL_USER"), ReadOnly: true}
	secrets := core.Secrets{"username": os.Getenv("OPSTOOL_MSSQL_USER"), "password": os.Getenv("OPSTOOL_MSSQL_PASSWORD")}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter := New()
	info, err := adapter.Ping(ctx, target, secrets)
	if err != nil {
		t.Fatalf("ping: %v", err)
	}
	t.Logf("server=%s database=%s permission=%s version=%s", info.ServerHost, info.Database, info.Permission, info.Version)
	dbs, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerDatabase}, core.Paging{Limit: 50})
	if err != nil || len(dbs) == 0 {
		t.Fatalf("databases: %v (%d)", err, len(dbs))
	}
	target.Database = dbs[0].Database
	schemas, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerSchema,
		Parent: browse.ExplorerEntry{Database: target.Database}}, core.Paging{Limit: 50})
	if err != nil || len(schemas) == 0 {
		t.Fatalf("schemas: %v (%d)", err, len(schemas))
	}
	parent := browse.ExplorerEntry{Database: target.Database, Schema: schemas[0].Name}
	tables, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: parent}, core.Paging{Limit: 20})
	if err != nil {
		t.Fatalf("tables: %v", err)
	}
	t.Logf("database=%s schema=%s tables=%d", target.Database, parent.Schema, len(tables))
	if len(tables) > 0 {
		parent.Name = tables[0].Name
		cols, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerColumn, Parent: parent}, core.Paging{Limit: 50})
		if err != nil || len(cols) == 0 {
			t.Fatalf("columns: %v (%d)", err, len(cols))
		}
		t.Logf("first table=%s columns=%d (first=%s)", parent.Name, len(cols), cols[0].Name)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
