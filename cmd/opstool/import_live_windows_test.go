package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	"opstool/internal/core/credentials"
	"opstool/internal/core/datatransfer"
)

// TestLiveUIImportPostgres 只在显式 opt-in 时启动隔离的 PostgreSQL 15 集群，
// 从 runImport 真实接线（Preflight/Confirm/RunImport）写入并独立回读。
func TestLiveUIImportPostgres(t *testing.T) {
	if os.Getenv("OPSTOOL_UI_IMPORT_LIVE") != "1" {
		t.Skip("set OPSTOOL_UI_IMPORT_LIVE=1 for the isolated PostgreSQL UI import")
	}
	port, stop := startUIPostgres(t)
	defer stop()
	parent := v22CreateParent(t)
	dir := t.TempDir()
	store, err := assets.Open(filepath.Join(dir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	record := assets.Record{ID: "imp", Name: "ui-live", Driver: core.DriverPostgres, Host: "127.0.0.1",
		Port: port, Database: "postgres", Environment: core.EnvTesting, ReadOnly: true, CredentialRef: "cred"}
	if err := store.Save(record); err != nil {
		t.Fatal(err)
	}
	creds, err := credentials.Open(filepath.Join(dir, "creds.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.Put("cred", credentials.KindUserPass, map[string]string{"username": "postgres", "password": "unused"}); err != nil {
		t.Fatal(err)
	}
	d := &nativeWindow{hwnd: parent, dpi: 96, app: newAppState(),
		live: &liveWorkbench{ctx: context.Background(), assets: store, creds: creds}}
	d.app.module = moduleSQL
	n := &explorerNode{id: "schema", asset: "imp",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "postgres", Schema: "public"}}
	source := filepath.Join(dir, "ui.csv")
	if err := os.WriteFile(source, []byte("id,name\n1,甲\n2,乙\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.modal = modalDialog{open: true, kind: modalWizard, hwnd: parent, wizardNode: n,
		wizardHeaders: []string{"id", "name"}, wizardWrite: true, wizardBatch: 500, wizardTx: true}
	d.runImport(n, "ui_import", "public", datatransfer.SourceOptions{Path: source},
		[]datatransfer.ColumnMapping{{TargetColumn: "id"}, {TargetColumn: "name"}},
		[]datatransfer.NewColumn{{Name: "id", Type: datatransfer.TypeInteger}, {Name: "name", Type: datatransfer.TypeText}},
		datatransfer.ModeCreate, false, 500, false, -1)
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		d.drainPending()
		if d.modal.wizardTerminal != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(d.modal.wizardTerminal, "[完成]") || !strings.Contains(d.modal.wizardTerminal, "已提交 2 行") {
		t.Fatalf("terminal=%q log=%v", d.modal.wizardTerminal, d.modal.wizardLog)
	}
	readback, err := uiPostgresQuery(t, port, "SELECT count(*)||'/'||string_agg(name,',' ORDER BY id) FROM ui_import")
	if err != nil {
		t.Fatal(err)
	}
	if readback != "2/甲,乙" {
		t.Fatalf("readback=%q", readback)
	}
}

func uiPostgresQuery(t *testing.T, port int, query string) (string, error) {
	t.Helper()
	psql, err := exec.LookPath(filepath.Join(postgresBin(), "psql.exe"))
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, psql, "-h", "127.0.0.1", "-p", strconv.Itoa(port), "-U", "postgres",
		"-d", "postgres", "-tA", "-c", query).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("psql: %v: %s", err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

func startUIPostgres(t *testing.T) (int, func()) {
	t.Helper()
	bin := postgresBin()
	initdb := filepath.Join(bin, "initdb.exe")
	pgctl := filepath.Join(bin, "pg_ctl.exe")
	if _, err := os.Stat(initdb); err != nil {
		t.Skipf("PostgreSQL bin unavailable: %v", err)
	}
	dir, err := os.MkdirTemp("", "opstool-ui-pg-*")
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(dir, "pgdata")
	init := exec.Command(initdb, "-D", data, "-A", "trust", "-U", "postgres", "--encoding=UTF8", "--locale=C")
	init.Stdout, init.Stderr = nil, nil
	if err := init.Run(); err != nil {
		os.RemoveAll(dir)
		t.Fatalf("initdb: %v", err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.RemoveAll(dir)
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	log := filepath.Join(dir, "pg.log")
	start := exec.Command(pgctl, "-D", data, "-l", log, "-o", fmt.Sprintf("-p %d -h 127.0.0.1", port), "start", "-w")
	start.Stdout, start.Stderr = nil, nil
	if err := start.Run(); err != nil {
		os.RemoveAll(dir)
		t.Fatalf("pg_ctl start: %v", err)
	}
	stop := func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = exec.CommandContext(stopCtx, pgctl, "-D", data, "-m", "immediate", "stop", "-w").Run()
		os.RemoveAll(dir)
	}
	return port, stop
}

func postgresBin() string {
	if bin := os.Getenv("OPSTOOL_PG_BIN"); bin != "" {
		return bin
	}
	return `C:\Program Files\PostgreSQL\15\bin`
}

// TestLiveUIImportMSSQL 在隔离 LocalDB 上从 runImport 真实接线写入并回读。
func TestLiveUIImportMSSQL(t *testing.T) {
	if os.Getenv("OPSTOOL_UI_IMPORT_LIVE") != "1" {
		t.Skip("set OPSTOOL_UI_IMPORT_LIVE=1 for the isolated LocalDB UI import")
	}
	tool, err := exec.LookPath("sqllocaldb")
	if err != nil {
		t.Skip("sqllocaldb unavailable")
	}
	sqlcmd, err := exec.LookPath("sqlcmd")
	if err != nil {
		t.Skip("sqlcmd unavailable")
	}
	name := fmt.Sprintf("opstool_ui_%d", time.Now().UnixNano())
	if out, err := exec.Command(tool, "create", name).CombinedOutput(); err != nil {
		t.Fatalf("create LocalDB: %v: %s", err, out)
	}
	t.Cleanup(func() {
		_, _ = exec.Command(tool, "stop", name).CombinedOutput()
		_, _ = exec.Command(tool, "delete", name).CombinedOutput()
	})
	if out, err := exec.Command(tool, "start", name).CombinedOutput(); err != nil {
		t.Fatalf("start LocalDB: %v: %s", err, out)
	}
	info, err := exec.Command(tool, "info", name).CombinedOutput()
	if err != nil {
		t.Fatalf("info LocalDB: %v: %s", err, info)
	}
	pipe := ""
	for _, line := range strings.Split(string(info), "\n") {
		if at := strings.Index(strings.ToLower(line), "pipe name:"); at >= 0 {
			pipe = strings.TrimSpace(line[at+len("pipe name:"):])
		}
	}
	if !strings.HasPrefix(pipe, `np:\\.\pipe\`) {
		t.Fatalf("LocalDB pipe missing: %s", info)
	}
	login, password := "opstool_ui_login", "Ui!Import#2026x"
	bootstrap := fmt.Sprintf(`IF DB_ID(N'ui_import_db') IS NOT NULL BEGIN ALTER DATABASE [ui_import_db] SET SINGLE_USER WITH ROLLBACK IMMEDIATE; DROP DATABASE [ui_import_db]; END;
IF EXISTS (SELECT 1 FROM sys.server_principals WHERE name=N'%s') DROP LOGIN [%s];
CREATE DATABASE [ui_import_db];
CREATE LOGIN [%s] WITH PASSWORD=N'%s', CHECK_POLICY=OFF;
ALTER SERVER ROLE sysadmin ADD MEMBER [%s];`, login, login, login, password, login)
	if out, err := exec.Command(sqlcmd, "-S", pipe, "-E", "-b", "-Q", bootstrap).CombinedOutput(); err != nil {
		t.Fatalf("bootstrap: %v: %s", err, out)
	}
	t.Cleanup(func() {
		cleanup := fmt.Sprintf(`IF DB_ID(N'ui_import_db') IS NOT NULL BEGIN ALTER DATABASE [ui_import_db] SET SINGLE_USER WITH ROLLBACK IMMEDIATE; DROP DATABASE [ui_import_db]; END;
IF EXISTS (SELECT 1 FROM sys.server_principals WHERE name=N'%s') DROP LOGIN [%s];`, login, login)
		_, _ = exec.Command(sqlcmd, "-S", pipe, "-E", "-Q", cleanup).CombinedOutput()
	})
	parent := v22CreateParent(t)
	dir := t.TempDir()
	store, err := assets.Open(filepath.Join(dir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	record := assets.Record{ID: "imp", Name: "ui-mssql", Driver: core.DriverMSSQL, Host: pipe, Port: 1433,
		Database: "ui_import_db", Environment: core.EnvTesting, ReadOnly: true, TLSMode: core.TLSDisable, CredentialRef: "cred"}
	if err := store.Save(record); err != nil {
		t.Fatal(err)
	}
	creds, err := credentials.Open(filepath.Join(dir, "creds.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.Put("cred", credentials.KindUserPass, map[string]string{"username": login, "password": password}); err != nil {
		t.Fatal(err)
	}
	d := &nativeWindow{hwnd: parent, dpi: 96, app: newAppState(),
		live: &liveWorkbench{ctx: context.Background(), assets: store, creds: creds}}
	d.app.module = moduleSQL
	n := &explorerNode{id: "dbo", asset: "imp",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "ui_import_db", Schema: "dbo"}}
	source := filepath.Join(dir, "ui.csv")
	if err := os.WriteFile(source, []byte("id,name\n1,甲\n2,乙\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.modal = modalDialog{open: true, kind: modalWizard, hwnd: parent, wizardNode: n,
		wizardHeaders: []string{"id", "name"}, wizardWrite: true, wizardBatch: 500, wizardTx: true}
	d.runImport(n, "ui_import", "dbo", datatransfer.SourceOptions{Path: source},
		[]datatransfer.ColumnMapping{{TargetColumn: "id"}, {TargetColumn: "name"}},
		[]datatransfer.NewColumn{{Name: "id", Type: datatransfer.TypeInteger}, {Name: "name", Type: datatransfer.TypeText}},
		datatransfer.ModeCreate, false, 500, false, -1)
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		d.drainPending()
		if d.modal.wizardTerminal != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(d.modal.wizardTerminal, "[完成]") || !strings.Contains(d.modal.wizardTerminal, "已提交 2 行") {
		t.Fatalf("terminal=%q log=%v", d.modal.wizardTerminal, d.modal.wizardLog)
	}
	readback, err := exec.Command(sqlcmd, "-S", pipe, "-U", login, "-P", password, "-d", "ui_import_db", "-h", "-1", "-W",
		"-Q", "SET NOCOUNT ON; SELECT CAST(COUNT(*) AS varchar)+'/'+STRING_AGG(name,',') WITHIN GROUP (ORDER BY id) FROM dbo.ui_import;").CombinedOutput()
	if err != nil {
		t.Fatalf("readback: %v: %s", err, readback)
	}
	if got := strings.TrimSpace(string(readback)); got != "2/甲,乙" {
		t.Fatalf("readback=%q", got)
	}
}
