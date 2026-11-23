# V803 · 只读 SQL 原生走查与结果导出 · FINAL（D591–D620）

## 摘要

- 工作树：`…\long-run-v8\deepseek-ui`，分支 `v8-deepseek`；起始 `v8-V803-start` = `f6971a6`（= V801-end）
- 结论：30 轮，PASS 26 / PARTIAL 4（D592 授权 PG 回环、D607 原生另存对话框、D615 授权库只读写入、D616 前台对话框证据）/ BLOCKED 0。

## 参考出处（R01/R03）

- v7 R01（`schema_refresh.go` `startNodeRefresh`/`resumeSchemaReexpand`、`schema_paging.go` `trimSchemaPage`）、R03（`datagrid_filter.go` `VisibleDataIndices`、`result_nav.go` `shiftResultSet`、`exportio.go` `WriteAtomic`）。
- OpsTool 落点：`clampCatalogOffset`/`refreshCatalogLevel`（catalog 局部刷新/页回退）、`buildExportSnapshot`（冻结行序 + RunID，不重跑）、`writeCSV`（BOM/转义/原子写，Codex 共享）。

## 本线实现（可独立测试）

- `cmd/opstool/ui_v8_sql_export_windows.go`（新建对应测试 `ui_v8_sql_export_windows_test.go`）：
  - `TestV803CSVWriteBOMQuoteFormula`：真实临时目录写 CSV → UTF-8 BOM、表头=列标签、逗号引号转义、`=` 公式前置 `'` 保护、换行单元格加引号。
  - `TestV803CSVCancelPreservesOldFile`：已取消 ctx → 返回错误、旧文件字节保持、无 `.opstool-*` 残留临时文件。
  - `TestV803ExportSnapshotOrderAndNoRerun`：`buildExportSnapshot` 按排序冻结行序 + RunID 固定、不改原行。
  - `TestV803NullVsEmptyInCSV`：NULL vs 空串区分（CSV 原值均空；`cellOriginal` 标记 NULL）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV803` | 0 | 4 项 PASS |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` / `-paintprobe` | 0 | PASS（gdi-handles 104→104） |

## 证据

- `shots/D591-result-126.png`（126 行 1440×900@96 模拟）、`shots/D612-wide-10k.png`（10000 行宽表）
- `checks/D591-D595-baseline.txt` … `D611-D620-delivery.txt`（六组证据）
- 六组 SHA：`c2ad848`(D591-595)、`7de2daa`(D596-600)、`c3fb198`(D601-605)、`ec0c37a`(D606-610)、`b8de3ed`(D611-615)、`2327fc5`(D616-620)。

## 待验（PARTIAL / 复现）

- **D592/D615**：真实 PostgreSQL 只读回环库——本会话无授权 PG 库；复现：`opstool -live` 绑定授权只读角色 → 展开两层目录/执行/复制/导出，核对只读拒绝写入。
- **D607/D616**：原生另存为对话框取消/完成——headless 无桌面；复现：交互桌面导出 CSV → 取消（旧文件不变）/保存（新文件）核对字节与 BOM。
- 真实系统剪贴板复制见 V809 D696。
