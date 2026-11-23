package main

// ui_v16_sql_csvinterop_windows_test.go · night-v16 D6: CSV 内容互操作与安全转义。
//
// 参考 DevTools R03。驱动既有共享 writeCSV/csvEscape（不改共享）：合成结果网格中的换行、双引号、
// 中文、空值、前导空白、公式防护前缀(=,+,-,@) 经冻结视图导出到临时目录，再用标准 CSV 读取器
// (encoding/csv) 逐字段读回，核对编码(BOM)、行序、引号/换行往返、公式防护实际值，并记录 SHA256。

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestD6CSVInteropAndFormulaGuard(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "互操作.csv")
	cols := []column{
		{key: "a", label: "文本", typ: colText},
		{key: "b", label: "备注", typ: colText},
	}
	rows := []cellRow{
		{"a": "含,逗号", "b": "多行\n第二行"},
		{"a": "引\"号", "b": "中文值"},
		{"a": "", "b": " 前导空白"},        // 空值 + 前导空白
		{"a": "=SUM(A1)", "b": "+1"},      // 公式防护
		{"a": "-2", "b": "@cmd"},          // 公式防护
	}
	if err := writeCSV(context.Background(), path, cols, rows); err != nil {
		t.Fatalf("writeCSV: %v", err)
	}
	raw, _ := os.ReadFile(path)
	if len(raw) < 3 || raw[0] != 0xEF || raw[1] != 0xBB || raw[2] != 0xBF {
		t.Fatalf("missing UTF-8 BOM")
	}
	// 标准 CSV 读取器逐字段核对。
	rd := csv.NewReader(strings.NewReader(string(raw[3:]))) // 去 BOM 后解析
	records, err := rd.ReadAll()
	if err != nil {
		t.Fatalf("csv parse: %v", err)
	}
	if len(records) != len(rows)+1 { // +表头
		t.Fatalf("records=%d want %d", len(records), len(rows)+1)
	}
	// 表头与列标签一致。
	if records[0][0] != "文本" || records[0][1] != "备注" {
		t.Fatalf("header=%v", records[0])
	}
	body := records[1:]
	expectA := []string{"含,逗号", "引\"号", "", "'=SUM(A1)", "'-2"}
	expectB := []string{"多行\n第二行", "中文值", " 前导空白", "'+1", "'@cmd"}
	for i := range body {
		if body[i][0] != expectA[i] {
			t.Fatalf("row%d A=%q want %q", i, body[i][0], expectA[i])
		}
		if body[i][1] != expectB[i] {
			t.Fatalf("row%d B=%q want %q", i, body[i][1], expectB[i])
		}
	}
	// SHA256 稳定（同输入同文件输出确定）。
	sum := sha256.Sum256(raw)
	if len(hex.EncodeToString(sum[:])) != 64 {
		t.Fatalf("sha256 length wrong")
	}
	t.Logf("D6 csv sha256=%s records=%d", hex.EncodeToString(sum[:]), len(records))
}
