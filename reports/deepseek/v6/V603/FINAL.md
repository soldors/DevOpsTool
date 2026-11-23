# V603 · SQL 结果表浏览与宽表细节 · FINAL（D291–D320）

## 摘要

- 工作树：`…\long-run-v6\deepseek-ui`，分支 `v6-deepseek`
- 起始：`v6-V603-start` = `57b5392`（= V601-end）
- 结论：30 轮 PASS 30 / PARTIAL 0 / BLOCKED 0。结果表浏览、宽表、排序/筛选/分页、复制、导出与详情在既有实现上复验通过；新增 `ui_v6_sql_grid_windows_test.go` 直接回归列宽/滚动/排序/分页。

## 关键实现与验证

- 列宽：`resultColumnWidths`（最小 110，内容感知至 248，文本列拉伸填满）；滚动上限 `gridScrollLimit=total+index-avail` 夹紧（`TestV603ColumnWidthsMinAndStretch`）。
- 排序：数字列数值序、live 用 `coreview.CompareCells`（NULL 感知）、mock 数值/字符串比较（`TestV603SortNullAndNumeric`）。
- 筛选到空再清除：行数回正、页码/选中回正（`TestV603FilterToEmptyThenClear`）。
- 分页收敛：页容量与末页剩余合法（`TestV603LastPageConvergence`）。
- 复制：TSV 原值（`rowOriginal`，NULL 显式、空串空字段、原列序）与 CSV 导出注入防护分离（`TestFollowupCopy*`/`TestCSVEscaping`/`TestD26BigResultFilterSortExportOrder`）。
- 详情：行详情/抽屉显示完整列标签与原值（复用 inspector，`TestFollowupInspectorButtonRendersWhenSelected`）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV603` | 0 | 4 项 PASS |
| 结果表定向（20 项 D26/V4Result/CSV/Copy/D56） | 0 | 全 PASS |
| `-smoke -render gdi` / `-paintprobe` / `-keyboardprobe` | 0 | PASS |

## 样本（机器 Win11 内核 AMD64, Go1.26.1, 本机 150%）

- `shots/D292-result-126.png`（126 行, 浅 1440×900@96 模拟）
- `shots/D292-wide-10k.png`（10000 行·812ms, 12 列, NULL 备注, 1/1667 页）
- `shots/D311-dpi144.png`（1000×720@144 模拟, 实 1500×1000 屏幕上限）
- `shots/D310-empty.png`（空结果）、`shots/D308-dark.png`（深色）

## 待验

- 真实 PostgreSQL 宽表/性能、真实系统剪贴板：待实机。
- 排序对 NULL 的展示口径（mock NULL 参与排序为最小/空）：由 live `coreview.CompareCells` 精确处理，真实库待验。
