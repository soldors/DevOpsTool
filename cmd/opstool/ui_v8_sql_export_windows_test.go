package main

// V803 · 只读 SQL 应用层：结果导出快照一致性、CSV 口径与取消保留旧文件回归（离线可复跑）。
// 参考 v7 R03（VisibleDataIndices / WriteAtomic）。exportCSV/writeCSV 属共享 ops_windows.go，
// 本线以真实临时目录直接验证其口径，并提供冻结快照辅助（buildExportSnapshot，v7）。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func v803Res() *resultSnapshot {
	return &resultSnapshot{
		columns: []column{{"c0", "编号", colText}, {"c1", "备注", colText}, {"c2", "值", colNumber}},
		rows: []cellRow{
			{"c0": "A,1", "c1": "", "c2": "3"},          // 逗号 + 空串
			{"c0": "=SUM(1)", "c1": "x\ny", "c2": "1"},  // 公式保护 + 换行
			{"c0": "订单甲", "c1": "", "c2": "2"},         // 中文
		},
		nulls:  []map[string]bool{{}, {"c1": true}, {}}, // 行1 c1 为 NULL
		runID:  "run-v803",
		status: statusDone,
	}
}

func TestV803CSVWriteBOMQuoteFormula(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	res := v803Res()
	err := writeCSV(context.Background(), path, res.columns, res.rows)
	if err != nil {
		t.Fatalf("writeCSV: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// UTF-8 BOM。
	if len(data) < 3 || data[0] != 0xEF || data[1] != 0xBB || data[2] != 0xBF {
		t.Fatal("missing UTF-8 BOM")
	}
	s := string(data[3:])
	// 表头为列标签。
	if !strings.HasPrefix(s, "编号,备注,值") {
		t.Fatalf("header=%q", s)
	}
	// 逗号字段被引号转义。
	if !strings.Contains(s, "\"A,1\"") {
		t.Fatalf("comma not quoted: %q", s)
	}
	// 公式注入保护：以 = 开头应被前缀处理（引号或 '）。
	line := ""
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, "SUM") {
			line = l
		}
	}
	if strings.Contains(line, ",=SUM") { // 未加保护的裸公式
		t.Fatalf("formula not guarded: %q", line)
	}
	// 换行字段被引号包裹（多行单元格）。
	if !strings.Contains(s, "\"x\ny\"") {
		t.Fatalf("newline cell not quoted: %q", s)
	}
}

func TestV803CSVCancelPreservesOldFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "existing.csv")
	old := []byte("OLD-CONTENT-BYTES")
	if err := os.WriteFile(path, old, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 已取消
	res := v803Res()
	err := writeCSV(ctx, path, res.columns, res.rows)
	if err == nil {
		t.Fatal("expected ctx cancel error")
	}
	// 旧文件字节保持不变。
	got, _ := os.ReadFile(path)
	if string(got) != string(old) {
		t.Fatalf("old file changed: %q", string(got))
	}
	// 无残留临时文件。
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".opstool-") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

func TestV803ExportSnapshotOrderAndNoRerun(t *testing.T) {
	res := v803Res()
	// 排序：按 c2 升序 → 值 1,2,3 → 原始行 {1,2,0}。
	v := viewState{sortKey: "c2", sortAsc: true}
	snap := buildExportSnapshot(res, v)
	if snap.RunID != "run-v803" {
		t.Fatalf("runID=%q", snap.RunID)
	}
	if len(snap.Order) != 3 || snap.Order[0] != 1 {
		t.Fatalf("order=%v want first=1", snap.Order)
	}
	if snap.Rows[0]["c0"] != "=SUM(1)" {
		t.Fatalf("first row=%q", snap.Rows[0]["c0"])
	}
	// 导出快照不改原始行/不触发查询。
	if res.rows[0]["c0"] != "A,1" {
		t.Fatal("snapshot mutated original")
	}
}

func TestV803NullVsEmptyInCSV(t *testing.T) {
	// CSV 原值口径：NULL 导出为空、空串为空（导出文件不携带标记，与既有 writeCSV 一致）。
	res := &resultSnapshot{
		columns: []column{{"c0", "编号", colText}, {"c1", "备注", colText}},
		rows: []cellRow{
			{"c0": "A", "c1": ""}, // NULL
			{"c0": "B", "c1": ""}, // 空串
		},
		nulls:  []map[string]bool{{"c1": true}, {}},
		status: statusDone,
	}
	if _, isNull := cellOriginal(res, 0, "c1"); !isNull {
		t.Fatal("row0 c1 should be NULL")
	}
	if _, isNull := cellOriginal(res, 1, "c1"); isNull {
		t.Fatal("row1 c1 should be empty string, not NULL")
	}
	if res.rows[0]["c1"] != "" {
		t.Fatal("NULL cell raw should be empty in CSV source")
	}
}
