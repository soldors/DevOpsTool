package mssql

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
)

var localDBFixtureSeq atomic.Uint64

type localDBFixture struct {
	name          string
	tool          string
	sqlcmd        string
	target        core.Target
	adminLogin    string
	adminPassword string
}

func fixturePassword() string {
	value := make([]byte, 24)
	if _, err := rand.Read(value); err != nil {
		panic(err)
	}
	return "Aa1!" + hex.EncodeToString(value)
}

func fixtureSQLString(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func (f localDBFixture) exec(ctx context.Context, query string) error {
	cmd := exec.CommandContext(ctx, f.sqlcmd, "-S", f.target.Host, "-E", "-C", "-b", "-h", "-1")
	cmd.Stdin = strings.NewReader("SET NOCOUNT ON;\n" + query)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("sqlcmd: %w: %s", err, out)
	}
	return nil
}

func startLocalDBFixture(t *testing.T) localDBFixture {
	t.Helper()
	if runtime.GOOS != "windows" || os.Getenv("OPSTOOL_MSSQL_LIVE") != "1" || os.Getenv("OPSTOOL_MSSQL_ALLOW_FIXTURE") != "1" {
		t.Skip("set OPSTOOL_MSSQL_LIVE=1 and OPSTOOL_MSSQL_ALLOW_FIXTURE=1 on Windows to create an isolated LocalDB fixture")
	}
	tool, err := exec.LookPath("sqllocaldb")
	if err != nil {
		t.Skip("sqllocaldb is unavailable")
	}
	sqlcmd, err := exec.LookPath("sqlcmd")
	if err != nil {
		t.Skip("sqlcmd is unavailable")
	}
	name := fmt.Sprintf("opstool_%d_%d_%d", os.Getpid(), time.Now().UnixNano(), localDBFixtureSeq.Add(1))
	if out, err := exec.Command(tool, "create", name).CombinedOutput(); err != nil {
		t.Fatalf("create isolated LocalDB %s: %v: %s", name, err, out)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = exec.CommandContext(ctx, tool, "stop", name).CombinedOutput()
		if out, err := exec.CommandContext(ctx, tool, "delete", name).CombinedOutput(); err != nil {
			t.Errorf("delete isolated LocalDB %s: %v: %s", name, err, out)
			return
		}
		out, err := exec.CommandContext(ctx, tool, "info").CombinedOutput()
		if err != nil {
			t.Errorf("list LocalDB instances after cleanup: %v: %s", err, out)
			return
		}
		for _, line := range strings.Split(string(out), "\n") {
			if strings.EqualFold(strings.TrimSpace(line), name) {
				t.Errorf("isolated LocalDB %s remained after cleanup", name)
			}
		}
	})
	if out, err := exec.Command(tool, "start", name).CombinedOutput(); err != nil {
		t.Fatalf("start isolated LocalDB %s: %v: %s", name, err, out)
	}
	out, err := exec.Command(tool, "info", name).CombinedOutput()
	if err != nil {
		t.Fatalf("inspect isolated LocalDB %s: %v: %s", name, err, out)
	}
	pipe := ""
	for _, line := range strings.Split(string(out), "\n") {
		if at := strings.Index(strings.ToLower(line), "pipe name:"); at >= 0 {
			pipe = strings.TrimSpace(line[at+len("pipe name:"):])
			break
		}
	}
	if !strings.HasPrefix(pipe, `np:\\.\pipe\`) {
		t.Fatalf("LocalDB %s pipe name missing: %s", name, out)
	}
	target := core.Target{AssetID: "localdb-fixture", Driver: core.DriverMSSQL,
		Host: pipe, Port: 1433, Database: "master", TLSMode: core.TLSDisable, ReadOnly: true}
	fixture := localDBFixture{name: name, tool: tool, sqlcmd: sqlcmd, target: target,
		adminLogin: "opstool_admin_" + strings.TrimPrefix(name, "opstool_"), adminPassword: fixturePassword()}
	bootstrap := "CREATE LOGIN " + quoteIdent(fixture.adminLogin) + " WITH PASSWORD = " + fixtureSQLString(fixture.adminPassword) +
		", CHECK_POLICY = OFF; ALTER SERVER ROLE sysadmin ADD MEMBER " + quoteIdent(fixture.adminLogin) + ";"
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := fixture.exec(ctx, bootstrap); err != nil {
		t.Fatalf("bootstrap isolated LocalDB SQL administrator: %v", err)
	}
	return fixture
}
