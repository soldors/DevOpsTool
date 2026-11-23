# V703 · SQL 结果导航与 CSV 快照一致性 · FINAL（D441–D470）

## 摘要

- 工作树：`…\long-run-v7\deepseek-ui`，分支 `v7-deepseek`；起始 `v7-V703-start` = `66360fb`（= V701-end）
- 结论：30 轮，PASS 29 / PARTIAL 1（D465 真实前台剪贴板/另存为）/ BLOCKED 0。

## 参考出处与采纳（R03）

- DevTools `8970b93`：
  - `internal/ui/components/datagrid_filter.go` 的 `VisibleDataIndices`：**采纳**「原始行与可见行分离」→ 落点 `absRowAt`/`visibleIndexOfAbs`/`relocateSelection`（稳定绝对行身份）。
  - `internal/modules/sql_query/result_nav.go` 的 `shiftResultSet`（列表边界）：**采纳**页/选择收敛语义 → `relocateSelection` clamp。
  - `internal/exportio/exportio.go` 的 `WriteAtomic`（取消保留目标）：**复用验证** OpsTool `writeCSV`（Codex 代码，临时文件+rename+取消）。

## 本线实现（可独立测试）

- `cmd/opstool/ui_v7_sql_selection_windows.go`（新增）：`absRowAt`、`visibleIndexOfAbs`、`relocateSelection`、`exportSnapshot`、`buildExportSnapshot`（冻结列/原值行/顺序/runID，不重跑）。
- 验证共享导出语义（`ops_windows.go` exportCSV/writeCSV 属 Codex）：`exportCSV` 已 `snap := *s.result` + 调用时取 `order`，用既有快照 `snap.rows[row]`，**不重跑查询**；`writeCSV` BOM+引号+公式保护+临时文件取消保留（既有测试 `TestCSVEscaping`/`TestWriteCSVPreservesDestinationOnCancel` 通过）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV703` | 0 | 5 项 PASS |
| CSV/结果定向（CSV/WriteCSV/D26/V4Result/FollowupCopy） | 0 | 全 PASS |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` | 0 | PASS |

## 证据

- `shots/D444-wide-10k.png`（10k 宽表 1440×900@96 模拟）
- `shots/D464-dpi144.png`（1000×720@144 模拟，实 1500×1000）
- `shots/D463-compact.png`（紧凑 1000×720@96 模拟）

## 待验 / 授权限制

- **PARTIAL D465**：真实前台剪贴板复制与「另存为」对话框需交互桌面（本会话 headless），逻辑以注入/临时目录单测覆盖；复现：授权桌面 `-render gdi`，选中行 Ctrl+C / 导出 CSV 另存为，核对成功与占用失败。
- 结果预览上限 10,000 行（`truncated` 标记）；真实 PostgreSQL 宽表/性能待授权环境。
- 导出动作与验证钩子属共享（Codex）——本线 `buildExportSnapshot` 可对接，见 INTEGRATION。
