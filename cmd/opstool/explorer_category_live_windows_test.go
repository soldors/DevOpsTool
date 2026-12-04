package main

// 分类定义导出的隔离 SQL Server 验证：真实 LocalDB 上建对象，再走与菜单
// 相同的冻结请求/分页/定义读取/原子写入路径，核对导出内容与分类一致。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/mssql"
	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestCategoryExportLiveLocalDB(t *testing.T) {
	if os.Getenv("OPSTOOL_EXPLORER_CONTEXT_LIVE") != "1" {
		t.Skip("set OPSTOOL_EXPLORER_CONTEXT_LIVE=1 for isolated explorer fixtures")
	}
	tool, err := exec.LookPath("sqllocaldb")
	if err != nil {
		t.Skip("sqllocaldb unavailable")
	}
	sqlcmd, err := exec.LookPath("sqlcmd")
	if err != nil {
		t.Skip("sqlcmd unavailable")
	}
	name := fmt.Sprintf("cat_export_%d", time.Now().UnixNano())
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(tool, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("LocalDB %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	run("create", name)
	t.Cleanup(func() { run("stop", name); run("delete", name) })
	run("start", name)
	pipe := ""
	for _, line := range strings.Split(run("info", name), "\n") {
		if at := strings.Index(strings.ToLower(line), "pipe name:"); at >= 0 {
			pipe = strings.TrimSpace(line[at+len("pipe name:"):])
		}
	}
	if !strings.HasPrefix(pipe, "np:\\\\.\\pipe\\") {
		t.Fatal("LocalDB pipe unavailable")
	}
	execSQL := func(database, sql string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "q.sql")
		if err := os.WriteFile(path, []byte(sql), 0600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(sqlcmd, "-S", pipe, "-E", "-b", "-d", database, "-h", "-1", "-W", "-f", "65001", "-i", path).CombinedOutput()
		if err != nil {
			t.Fatalf("LocalDB query: %v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	execSQL("master", "CREATE DATABASE ["+name+"];\nGO\nCREATE LOGIN cat_login WITH PASSWORD=N'Cat!Fixture#26', CHECK_POLICY=OFF;\nALTER SERVER ROLE sysadmin ADD MEMBER cat_login;")
	t.Cleanup(func() {
		execSQL("master", "ALTER DATABASE ["+name+"] SET SINGLE_USER WITH ROLLBACK IMMEDIATE; DROP DATABASE ["+name+"];")
	})
	execSQL(name, "CREATE SCHEMA [cat];\nGO\n"+
		"CREATE TABLE [cat].base_table (id int PRIMARY KEY);\nGO\n"+
		"CREATE VIEW [cat].cat_view AS SELECT id FROM [cat].base_table;\nGO\n"+
		"CREATE FUNCTION [cat].cat_fn(@n int) RETURNS int AS BEGIN RETURN @n; END;\nGO\n"+
		"CREATE PROCEDURE [cat].cat_proc AS BEGIN SET NOCOUNT ON; SELECT 1; END;\nGO\n"+
		"CREATE TRIGGER [cat].cat_trg ON [cat].base_table AFTER INSERT AS BEGIN SET NOCOUNT ON; END;\nGO\n"+
		"CREATE SEQUENCE [cat].cat_seq START WITH 1 INCREMENT BY 1;\nGO\n"+
		"CREATE SYNONYM [cat].cat_syn FOR [cat].cat_view;")

	reader := mssql.New()
	defer reader.Close()
	target := core.Target{AssetID: "ms", Driver: core.DriverMSSQL, Host: pipe, Port: 1433, Database: name,
		ReadOnly: true, TLSMode: core.TLSDisable}
	secrets := core.Secrets{"username": "cat_login", "password": "Cat!Fixture#26"}
	parent := browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: name, Schema: "cat"}
	cases := []struct {
		kind browse.ExplorerKind
		name string
		mark string
	}{
		{browse.ExplorerView, "cat_view", "CREATE VIEW"},
		{browse.ExplorerFunction, "cat_fn", "CREATE FUNCTION"},
		{browse.ExplorerProcedure, "cat_proc", "CREATE PROCEDURE"},
		{browse.ExplorerTrigger, "cat_trg", "cat_trg"},
		{browse.ExplorerSequence, "cat_seq", "CREATE SEQUENCE"},
		{browse.ExplorerSynonym, "cat_syn", "CREATE SYNONYM"},
	}
	for _, tc := range cases {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		script, count, skipped, err := buildCategoryDefinitionScript(ctx, reader, target, secrets,
			browse.ExplorerRequest{Kind: tc.kind, Parent: parent})
		cancel()
		if err != nil || count != 1 {
			t.Fatalf("%s count=%d skipped=%v err=%v", tc.kind, count, skipped, err)
		}
		if !strings.Contains(script, tc.name) || !strings.Contains(script, tc.mark) {
			t.Fatalf("%s script missing identity: %s", tc.kind, script)
		}
		if tc.kind == browse.ExplorerTrigger && !strings.Contains(script, "base_table") {
			t.Fatalf("trigger script lost parent: %s", script)
		}
	}
	// 筛选只导出目标分类中的匹配对象；分页/冻结请求与菜单一致。
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	script, count, skipped, err := buildCategoryDefinitionScript(ctx, reader, target, secrets,
		browse.ExplorerRequest{Kind: browse.ExplorerFunction, Parent: parent, Search: "cat_fn", Descending: true})
	cancel()
	if err != nil || count != 1 || len(skipped) != 0 || !strings.Contains(script, "cat_fn") {
		t.Fatalf("filtered export count=%d skipped=%v err=%v", count, skipped, err)
	}
	// 原子落盘并读回。
	path := filepath.Join(t.TempDir(), "cat-definitions.sql")
	if written, _, err := exportCategoryDefinitionsTo(context.Background(), reader, target, secrets,
		browse.ExplorerRequest{Kind: browse.ExplorerSynonym, Parent: parent}, path); err != nil || written != 1 {
		t.Fatalf("synonym export written=%d err=%v", written, err)
	}
	body, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(body), "CREATE SYNONYM") || !strings.Contains(string(body), "cat_syn") {
		t.Fatalf("exported file mismatch: %v %s", err, body)
	}
}
