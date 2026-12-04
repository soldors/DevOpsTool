package main

// 分类定义导出回归：跨页/重载/父对象、跳过原因、取消与原子落盘。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestCategoryExportAcrossPagesKeepsOverloadsAndParents(t *testing.T) {
	entries := []browse.ExplorerEntry{}
	for i := 0; i < 230; i++ {
		entries = append(entries, browse.ExplorerEntry{Kind: browse.ExplorerFunction, Database: "orders", Schema: "public",
			Name: fmt.Sprintf("fn_%03d", i), OID: uint32(1000 + i), Signature: "int"})
	}
	// 同名重载：保留两份；触发器带父对象身份。
	entries = append(entries,
		browse.ExplorerEntry{Kind: browse.ExplorerFunction, Database: "orders", Schema: "public", Name: "calc", OID: 9001, Signature: "int"},
		browse.ExplorerEntry{Kind: browse.ExplorerFunction, Database: "orders", Schema: "public", Name: "calc", OID: 9002, Signature: "text"},
	)
	defs := map[string]string{}
	for _, e := range entries {
		defs[fakeDefKey(e)] = "DEFINITION " + e.Name + " " + e.Signature
	}
	reader := &fakeCategoryReader{entries: entries, defs: defs, defErrs: map[string]error{}, pageSize: 100}
	request := browse.ExplorerRequest{Kind: browse.ExplorerFunction,
		Parent: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "orders", Schema: "public"}, Search: "fn_", Descending: true}
	script, count, skipped, err := buildCategoryDefinitionScript(context.Background(), reader, core.Target{AssetID: "pg1"}, nil, request)
	if err != nil {
		t.Fatal(err)
	}
	if count != 230 || len(skipped) != 0 {
		t.Fatalf("count=%d skipped=%v", count, skipped)
	}
	if strings.Contains(script, "fn_999") || !strings.Contains(script, "fn_229") {
		t.Fatal("filter must be honored across pages")
	}
	// 重载单独导出：全量请求下两份 calc 都要在脚本里。
	all := &fakeCategoryReader{entries: entries, defs: defs, defErrs: map[string]error{}, pageSize: 100}
	script, count, skipped, err = buildCategoryDefinitionScript(context.Background(), all, core.Target{AssetID: "pg1"}, nil,
		browse.ExplorerRequest{Kind: browse.ExplorerFunction, Parent: request.Parent})
	if err != nil || count != len(entries) || len(skipped) != 0 {
		t.Fatalf("all count=%d skipped=%v err=%v", count, skipped, err)
	}
	if !strings.Contains(script, "calc(int)") || !strings.Contains(script, "calc(text)") {
		t.Fatal("overload signatures must both be preserved")
	}
	// 所有目录页都携带冻结的筛选与排序。
	for _, req := range reader.requests {
		if req.Kind == browse.ExplorerFunction {
			if req.Search != "fn_" || !req.Descending || req.Parent.Schema != "public" {
				t.Fatalf("request not frozen: %+v", req)
			}
		}
	}
}

func TestCategoryExportSkipReasonsAndCancelKeepsTarget(t *testing.T) {
	entries := []browse.ExplorerEntry{
		{Kind: browse.ExplorerView, Database: "orders", Schema: "public", Name: "ok_view", OID: 1},
		{Kind: browse.ExplorerView, Database: "orders", Schema: "public", Name: "no_def", OID: 2},
		{Kind: browse.ExplorerView, Database: "orders", Schema: "public", Name: "denied", OID: 3},
	}
	defs := map[string]string{fakeDefKey(entries[0]): "CREATE VIEW ok_view AS SELECT 1;"}
	defErrs := map[string]error{fakeDefKey(entries[2]): fmt.Errorf("permission denied")}
	reader := &fakeCategoryReader{entries: entries, defs: defs, defErrs: defErrs, pageSize: 100}
	script, count, skipped, err := buildCategoryDefinitionScript(context.Background(), reader, core.Target{AssetID: "pg1"}, nil,
		browse.ExplorerRequest{Kind: browse.ExplorerView, Parent: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "orders", Schema: "public"}})
	if err != nil || count != 1 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	if !strings.Contains(script, "ok_view") {
		t.Fatal("successful definition missing")
	}
	joined := strings.Join(skipped, " ")
	if !strings.Contains(joined, "no_def") || !strings.Contains(joined, "denied") {
		t.Fatalf("skip reasons missing: %v", skipped)
	}

	// 取消：目标文件保持原样，临时文件不残留。
	dir := t.TempDir()
	path := filepath.Join(dir, "view-definitions.sql")
	if err := os.WriteFile(path, []byte("ORIGINAL"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	written, _, err := exportCategoryDefinitionsTo(ctx, reader, core.Target{AssetID: "pg1"}, nil,
		browse.ExplorerRequest{Kind: browse.ExplorerView, Parent: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "orders", Schema: "public"}}, path)
	if err == nil || written != 0 {
		t.Fatalf("cancel must fail: written=%d err=%v", written, err)
	}
	body, _ := os.ReadFile(path)
	if string(body) != "ORIGINAL" {
		t.Fatalf("cancel replaced target: %q", body)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, ".opstool-ddl-*.tmp"))
	if len(matches) != 0 {
		t.Fatalf("temporary files left: %v", matches)
	}

	// 成功：原子替换并写完整脚本。
	written, skipped, err = exportCategoryDefinitionsTo(context.Background(), reader, core.Target{AssetID: "pg1"}, nil,
		browse.ExplorerRequest{Kind: browse.ExplorerView, Parent: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "orders", Schema: "public"}}, path)
	if err != nil || written != 1 {
		t.Fatalf("success written=%d err=%v", written, err)
	}
	body, _ = os.ReadFile(path)
	if !strings.Contains(string(body), "CREATE VIEW ok_view") || strings.Contains(string(body), "ORIGINAL") {
		t.Fatalf("unexpected target body: %q", body)
	}
}
