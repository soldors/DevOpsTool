package mssql

// 单元测试覆盖连接串映射、标识符转义、LIKE 转义、错误脱敏与分页折算；
// 真实 SQL Server 验证在 TestLiveCatalog 中，必须显式 opt-in（OPSTOOL_MSSQL_LIVE=1）。

import (
	"context"
	"database/sql"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/microsoft/go-mssqldb/msdsn"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestConnStringTCPAndDefaults(t *testing.T) {
	target := core.Target{Host: "127.0.0.1", Port: 0, Database: "master", ConnectUser: "test", ReadOnly: true}
	password := ` p@ss";encrypt=disable `
	dsn, err := ConnString(target, core.Secrets{"password": password})
	if err != nil {
		t.Fatalf("conn string: %v", err)
	}
	config, err := msdsn.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if config.Host != target.Host || config.Port != 1433 || config.User != target.ConnectUser ||
		config.Password != password || config.Database != target.Database || !config.ReadOnlyIntent ||
		config.Parameters[msdsn.Encrypt] != "true" {
		t.Fatal("SQL Server connection parameters did not round trip")
	}
}

func TestConnStringNamedPipe(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("named pipes require Windows")
	}
	for _, host := range []string{`np:\\.\pipe\MSSQL$SQLEXPRESS\sql\query`, `\\.\pipe\MSSQLSERVER\sql\query`} {
		dsn, err := ConnString(core.Target{Host: host, Port: 1433, Database: "master", ConnectUser: "sa"}, core.Secrets{"password": "x"})
		if err != nil {
			t.Fatalf("pipe host %q: %v", host, err)
		}
		config, err := msdsn.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(config.Protocols, []string{"np"}) || config.ProtocolParameters["np"] == nil || config.Port != 0 {
			t.Fatal("named pipe DSN did not select the pipe dialer with an explicit path")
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
	dsn, err := ConnString(core.Target{Host: "h", Port: 1433}, core.Secrets{})
	if runtime.GOOS == "windows" {
		if err != nil {
			t.Fatalf("Windows integrated authentication: %v", err)
		}
		config, parseErr := msdsn.Parse(dsn)
		if parseErr != nil || config.User != "" || config.Password != "" {
			t.Fatalf("integrated authentication must omit SQL credentials: %+v %v", config, parseErr)
		}
	} else if err == nil {
		t.Fatal("missing user should fail outside Windows")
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
	if got := likePattern(`a%b_c[1]\x`); got != `%a\%b\_c\[1\]\\x%` {
		t.Fatalf("pattern=%q", got)
	}
	args := likePatternArgs(`a%b_c[1]\x`)
	if len(args) != 2 || args[1].(sql.NamedArg).Name != "escape" || args[1].(sql.NamedArg).Value != `\` {
		t.Fatalf("escape argument=%+v", args)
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
		host = `np:\\.\pipe\sql\query`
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
		parent = tables[0]
		cols, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerColumn, Parent: parent}, core.Paging{Limit: 50})
		if err != nil || len(cols) == 0 {
			t.Fatalf("columns: %v (%d)", err, len(cols))
		}
		t.Logf("first table=%s columns=%d (first=%s)", parent.Name, len(cols), cols[0].Name)
		matches, page, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{
			Kind: browse.ExplorerSearch, Parent: browse.ExplorerEntry{Database: parent.Database, Schema: parent.Schema}, Search: parent.Name,
		}, core.Paging{Limit: 1})
		if err != nil || len(matches) != 1 || matches[0].OID != parent.OID || matches[0].Kind != parent.Kind || page.Total < 1 {
			t.Fatalf("object search: %d matches, %v", len(matches), err)
		}
		ddl, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{
			Kind: browse.ExplorerDefinition, Parent: parent,
		}, core.Paging{})
		if err != nil || len(ddl) != 1 || !strings.Contains(ddl[0].Detail, quoteIdent(cols[0].Name)) {
			t.Fatalf("table structure: %v", err)
		}
		for _, kind := range []browse.ExplorerKind{browse.ExplorerIndex, browse.ExplorerConstraint, browse.ExplorerTrigger, browse.ExplorerPartition} {
			if _, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: kind, Parent: parent}, core.Paging{Limit: 5}); err != nil {
				t.Fatalf("%s: %v", kind, err)
			}
		}
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
