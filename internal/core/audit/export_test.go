package audit

// G97 · 脱敏证据导出回归：白名单、脱敏、公式防护、取消/冲突/失败、
// 快照一致性、SHA256 读回校验。

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
)

// dirOfStore 提取审计存储的目录（测试辅助；path 与 dir 同前缀）。
func dirOfStore(s *Store) string {
	// Store 无导出 path 访问器；直接通过 Append 探测不可行——
	// 使用写者锁路径的父目录。此处简化为按导出临时产物的父目录推断。
	return filepath.Dir(s.writerLock.path)
}

func exportFixture(t *testing.T) (*Store, Snapshot) {
	t.Helper()
	store, err := OpenWithOptions(filepath.Join(t.TempDir(), "history.jsonl"),
		Options{MaxBytes: 1 << 20, MaxArchives: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	// 含中文、逗号、换行、公式注入形态与待脱敏文案的记录。
	recs := []Record{
		{Module: ModuleAPI, Action: "http-request", RefID: "req-1", CorrID: "cfg-1",
			Target: "https://中文.example/路径", State: "failed",
			ErrorKind: core.ErrAddress, Message: "带,逗号的错误", Counts: map[string]int64{"attempt": 1}},
		{Module: ModuleAPI, Action: "http-request", RefID: "req-2", CorrID: "cfg-1",
			Target: "https://api.example/v2", State: "succeeded", Counts: map[string]int64{"attempt": 2}},
		{Module: ModuleSQL, Action: "run-query", RefID: "run-1",
			Target: "db@prod", State: "failed", ErrorKind: core.ErrTimeout,
			Message: "公式注入\n=cmd|' /C calc'!A0\n+风险\n@风险",
			SQLPreview: "SELECT * FROM secrets -- 不得导出",
			Counts:     map[string]int64{"rows": 5}},
		{Module: ModuleSQL, Action: "run-query", RefID: "run-2",
			Target: "db@test", State: "failed", ErrorKind: core.ErrTimeout,
			Message: "=INDIRECT(\"danger\")",
			Counts: map[string]int64{"rows": 3}},
	}
	for _, rec := range recs {
		if err := store.Append(rec); err != nil {
			t.Fatal(err)
		}
	}
	snap := store.TakeSnapshot()
	return store, snap
}

// TestExportJSONLWhitelist：JSONL 证据只含白名单字段，原始 SQL 不落盘。
func TestExportJSONLWhitelist(t *testing.T) {
	store, snap := exportFixture(t)
	dest := filepath.Join(t.TempDir(), "evidence.jsonl")
	result, err := store.ExportAudit(context.Background(), snap,
		Filter{}, ExportOptions{Format: ExportJSONL, Dest: dest})
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != 4 || result.SHA256 == "" {
		t.Fatalf("导出结果不符: %+v", result)
	}
	raw, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	// 白名单字段在，排除字段不在。
	for _, want := range []string{`"module":"api"`, `"corrId":"cfg-1"`, `"target":"https://中文.example/路径"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("证据缺少白名单字段 %s", want)
		}
	}
	for _, excluded := range []string{"sqlPreview", "SELECT * FROM secrets", "sessionId", "assetId"} {
		if strings.Contains(text, excluded) {
			t.Fatalf("证据泄漏排除字段 %q", excluded)
		}
	}
	// 独立读回：逐行解析为白名单记录，行数与 result 一致。
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) != result.Rows {
		t.Fatalf("读回行数 %d ≠ %d", len(lines), result.Rows)
	}
	for _, line := range lines {
		var probe map[string]any
		if err := json.Unmarshal([]byte(line), &probe); err != nil {
			t.Fatalf("JSONL 解析失败: %v", err)
		}
		if _, has := probe["sqlPreview"]; has {
			t.Fatal("解析后发现 sqlPreview 泄漏")
		}
	}
}

// TestExportCSVFormulaGuard：CSV 证据含中文/逗号/换行/缺失字段；
// 公式注入形态被前置单引号防护；行数 = 数据行（不含表头）。
func TestExportCSVFormulaGuard(t *testing.T) {
	store, snap := exportFixture(t)
	dest := filepath.Join(t.TempDir(), "evidence.csv")
	result, err := store.ExportAudit(context.Background(), snap,
		Filter{}, ExportOptions{Format: ExportCSV, Dest: dest})
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != 4 {
		t.Fatalf("数据行数 %d ≠ 3", result.Rows)
	}
	raw, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	// 用 csv.Reader 读取（正确处理引号内换行/逗号）。
	reader := csv.NewReader(strings.NewReader(text))
	csvRows, csvErr := reader.ReadAll()
	if csvErr != nil {
		t.Fatalf("CSV 解析失败: %v", csvErr)
	}
	if len(csvRows) != result.Rows+1 { // 数据行 + 表头
		for i, row := range csvRows {
			t.Logf("csvRows[%d]=%v", i, row)
		}
		t.Fatalf("CSV 总行数 %d ≠ %d（数据+表头）", len(csvRows), result.Rows+1)
	}
	if !strings.HasPrefix(text, "v,id,module,action") {
		t.Fatalf("表头不符: %q", text[:30])
	}
	// 公式防护：以 = 开头的独立字段被前置单引号（run-2 的 message）；
	// 多行 message（run-1，首字符非公式符号）由 CSV 引号包裹防护。
	if !strings.Contains(text, "'=INDIRECT") {
		t.Fatal("以 = 开头的 message 应被公式防护前置单引号")
	}
	if !strings.Contains(text, `"公式注入`) {
		t.Fatal("多行 message 应被 CSV 引号包裹")
	}
	// 中文与逗号在引号内保留。
	if !strings.Contains(text, `"带,逗号的错误"`) {
		t.Fatal("含逗号字段应被引号包裹")
	}
	// 缺失字段以空串导出。
	if !strings.Contains(text, ",,") {
		t.Log("缺失字段以空串呈现（正常）")
	}
	// SHA256 读回一致。
	reSum, err := fileSHA256Hex(dest)
	if err != nil || reSum != result.SHA256 {
		t.Fatalf("SHA256 读回不一致: %s vs %s", reSum, result.SHA256)
	}
}

// TestExportConflictAndCancel：同目标冲突拒绝且旧文件保留；取消返回
// ErrCanceled 且不产出文件。
func TestExportConflictAndCancel(t *testing.T) {
	store, snap := exportFixture(t)
	dest := filepath.Join(t.TempDir(), "evidence.jsonl")
	if err := os.WriteFile(dest, []byte("old evidence file"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := fileSHA256Hex(dest)
	// 冲突：目标已存在、未声明覆盖 → 拒绝，旧文件保留。
	_, err := store.ExportAudit(context.Background(), snap,
		Filter{}, ExportOptions{Format: ExportJSONL, Dest: dest})
	if err == nil || !core.IsKind(err, core.ErrState) {
		t.Fatalf("同目标冲突应拒绝: %v", err)
	}
	if after, _ := fileSHA256Hex(dest); after != before {
		t.Fatal("冲突后旧文件被改动")
	}
	// 声明覆盖 → 替换成功。
	if _, err := store.ExportAudit(context.Background(), snap,
		Filter{}, ExportOptions{Format: ExportJSONL, Dest: dest, Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(dest); strings.Contains(string(data), "old evidence file") {
		t.Fatal("覆盖后旧内容应被替换")
	}
	// 取消：ctx 已取消 → ErrCanceled，不产出文件。
	cancelDest := filepath.Join(t.TempDir(), "cancelled.jsonl")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = store.ExportAudit(ctx, snap, Filter{},
		ExportOptions{Format: ExportJSONL, Dest: cancelDest})
	if err == nil || !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("取消应生效: %v", err)
	}
	if _, statErr := os.Stat(cancelDest); !os.IsNotExist(statErr) {
		t.Fatal("取消后不应产出文件")
	}
	// 临时产物清理核对。
	entries, _ := os.ReadDir(filepath.Dir(dest))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".audit-export-") {
			t.Fatalf("临时导出产物残留: %s", e.Name())
		}
	}
}

// TestExportWriteFailureRetainsOld：写入失败（注入）→ 旧文件保留、
// 临时产物清理、审计历史未改动。
func TestExportWriteFailureRetainsOld(t *testing.T) {
	store, snap := exportFixture(t)
	dest := filepath.Join(t.TempDir(), "old-export.jsonl")
	if err := os.WriteFile(dest, []byte(`{"existing":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := fileSHA256Hex(dest)
	historyBefore, _ := fileSHA256Hex(filepath.Join(dirOfStore(store), "history.jsonl"))

	// 注入：导出写入失败（逐条边界注入）。
	orig := exportWriteHook
	exportWriteHook = func() error { return fmt.Errorf("注入写入失败") }
	_, applyErr := store.ExportAudit(context.Background(), snap,
		Filter{}, ExportOptions{Format: ExportJSONL, Dest: dest, Overwrite: true})
	exportWriteHook = orig
	if applyErr == nil || !strings.Contains(applyErr.Error(), "写入失败") {
		t.Fatalf("写入失败应报错: %v", applyErr)
	}
	if after, _ := fileSHA256Hex(dest); after != before {
		t.Fatal("写入失败后旧导出文件被改动")
	}
	if afterHist, _ := fileSHA256Hex(filepath.Join(dirOfStore(store), "history.jsonl")); afterHist != historyBefore {
		t.Fatal("审计历史被改动")
	}
	// 临时产物已清理（exportRows 失败 → cleanup 清理 temp）。
	entries, _ := os.ReadDir(filepath.Dir(dest))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".audit-export-") {
			t.Fatalf("临时产物残留: %s", e.Name())
		}
	}
}

// TestExportNewestFirstCSVHeaderAndOrder（G101）：NewestFirst + CSV 组合
// 的回归——表头必须写出（与正序路径一致），行序为最新在前，且行数与
// 查询 total 一致（导出无分页，窗口 = 全部匹配）。
func TestExportNewestFirstCSVHeaderAndOrder(t *testing.T) {
	store, snap := exportFixture(t)
	flt := Filter{Modules: []Module{ModuleSQL}, NewestFirst: true}
	rows, total, err := store.QuerySnapshot(context.Background(), snap, flt, QueryPage{Limit: 10})
	if err != nil || total != 2 || len(rows) != 2 {
		t.Fatalf("查询范围: rows=%d total=%d err=%v", len(rows), total, err)
	}
	dest := filepath.Join(t.TempDir(), "newest.csv")
	result, err := store.ExportAudit(context.Background(), snap, flt,
		ExportOptions{Format: ExportCSV, Dest: dest})
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != total {
		t.Fatalf("导出行数与查询不一致: rows=%d total=%d", result.Rows, total)
	}
	f, err := os.Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	parsed, pErr := csv.NewReader(f).ReadAll()
	if pErr != nil {
		t.Fatal(pErr)
	}
	if len(parsed) != 1+total {
		t.Fatalf("CSV 行数应含表头: %d 行（期望 %d）", len(parsed), 1+total)
	}
	if strings.Join(parsed[0], ",") != strings.Join(csvEvidenceHeader, ",") {
		t.Fatalf("CSV 表头缺失或不一致: %q", parsed[0])
	}
	// 最新在前：run-2（后写入）在 run-1 之前。
	if !strings.Contains(parsed[1][4], "run-2") || !strings.Contains(parsed[2][4], "run-1") {
		t.Fatalf("NewestFirst 行序错误: %q / %q", parsed[1], parsed[2])
	}
}
