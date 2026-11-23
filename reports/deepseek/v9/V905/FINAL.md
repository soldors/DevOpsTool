# V905 · SQL 宽表、CSV 进度与文件完整性 · FINAL（D811–D860）

## 摘要

- 工作树：`…\long-run-v9\deepseek-ui`，分支 `v9-deepseek`；起始 `v9-V905-start` = `54a2c79`（= V903-end）
- 结论：50 轮，PASS 46 / PARTIAL 4（D827 另存对话框、D846 前台剪贴板/另存、D847 真实 DPI、D850 前台缺席标记汇总）/ BLOCKED 0。
- **环境限制**：桌面锁屏（无前台对话框/剪贴板截图）；导出真实服务在用授权回环时另验。

## 参考出处与采纳（R03）

- DevTools `datagrid_filter.go` `VisibleDataIndices`、`result_nav.go` `shiftResultSet`、`exportio.go` `WriteAtomic` → OpsTool：`buildExportSnapshot`（冻结行序+RunID）、`clampCatalogOffset`、`writeCSV`（temp+rename 原子写、BOM、引号、公式保护）。

## 本线实现（可独立测试）

- `cmd/opstool/ui_v9_sql_export_windows.go`（+test）：
  - `exportPhase`（idle/running/canceling/done/failed/canceled）、`exportProgressLabel`（百分比/导出中…/正在取消…/终态）。
  - `exportAcceptProgress(cur, evRunID, rows)`：仅同 runID 且非终态接受（防覆盖终态/空重绘）。
  - `exportCanIgnoreCancel` / `exportReclickAction`：取消只作用本次；未完成再点击=取消不重启 SQL。
- 复用验证：`internal/core/export` 的 `TestCSVEncodingAndBOM`、`TestOrderAndColumnSelection`、`TestCancelCleansTempAndNoTarget`；`TestV803*`（真实临时目录 BOM/取消保留/行序）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV905` | 0 | 3 项 PASS |
| `go test ./internal/core/export/ -run 'TestCSVEncodingAndBOM|TestOrderAndColumnSelection|TestCancelCleansTempAndNoTarget'` | 0 | 3 项 PASS |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` / `-paintprobe` | 0 | PASS |

## 证据与十组 SHA

`checks/D811-D815-baseline.txt`…`D856-D860-delivery.txt`；`D843-D844-paintprobe.log`。
十组 SHA：`4bccb9a`(D811-815) `130504e`(D816-820) `92f7a52`(D821-825) `8c42ebb`(D826-830) `62df6b3`(D831-835) `a191d42`(D836-840) `71d7b9e`(D841-845) `a69d64e`(D846-850) `2c5f865`(D851-855) `4f816a4`(D856-860)。

## 待验（PARTIAL / 复现）

- **D827/D846**：解锁桌面后导出 CSV → 另存为取消（保留位置/行选择、旧文件字节不变）/保存（同快照字节一致/BOM）；系统剪贴板复制原值读回。
- **D847**：真实 100/125/150% 系统缩放（96/120/144 为 `-forcedpi` 模拟）。
- **D850**：本表 PARTIAL 汇总即前台缺席项清单。
