# D3747 · 文件哈希（可复验样本）
本包导出样本由 `ui_v33_sql_exportview_windows_test.go` 生成（3 行、3 列，含公式/时区/高精度值）：
- 表头 `ID,名称,备注`；升序首行 `1`、末行 `3`；
- 文件使用 UTF-8 BOM + CRLF（沿用 v32 D3476 断言）。
复验：运行 `定向运行 ./cmd/opstool -run 'TestV33ExportVisibleColumns|TestV33ExportFormulaGuard|TestV33ExportTimezonePrecision' -json -count=1`；
文件位于测试 `t.TempDir()`，哈希随内容确定（BOM+CRLF+保护前缀），可在测试中断言前后对比。

<!-- g10b -->
<!-- g10c -->
