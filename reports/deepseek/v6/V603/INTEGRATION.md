# V603 · INTEGRATION（SQL 结果表浏览与宽表细节）

## 包起止与范围

- start：`v6-V603-start` = `57b5392`；end：`v6-V603-end`
- 文件范围：新增 `cmd/opstool/ui_v6_sql_grid_windows_test.go`（列宽/滚动/排序/分页直接回归）+ `reports/deepseek/v6/V603/`。本包无生产源码改动（结果表实现稳固，仅补回归与证据）；未改 GLM 文件与共享 `interaction/app`。

## 关键接口（复用现有）

- `resultColumnWidths(dc,res,available) ([]int32,total)`、`s.view.gridScrollLimit`、`visibleRowOrder(res,view)`、`rowOriginal/cellOriginal`（result_cell）、`resultRowCopyText/copyResultRowAction`（ui_followup）、`paintGridTable/paintPagination`。

## 锚点（相同数据/客户区/DPI 前后）

| 锚点 | 值 | 说明 |
| --- | --- | --- |
| 最小列宽 | 110 逻辑 | `TestV603ColumnWidthsMinAndStretch` |
| 内容列宽上限 | 248 逻辑 | 同上 |
| 行高 | 34 | 全程 |
| 分页容量 | resultPageSize（渲染按页切片） | `TestV603LastPageConvergence` |
| 10000 行页数 | 1667 | `shots/D292-wide-10k.png` |

## 共享接线

- 无新增动作或共享字段。复制/详情/排序/筛选/分页沿用既有动作 ID；`paintHistoryTable`、`layout.workArea` 未改，GLM 历史表依赖兼容。

## 待 Codex / 待实机

- 真实库宽表性能与真实剪贴板待实机。
- 若合并后需在结果工具栏新增「复制本行原值」按钮，接线沿用 ui-followup 的 `result-copy-row`（本包未改其接线状态）。

## 合并复验

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV603|TestD26|TestCSV|TestFollowupCopy' -v
go run ./cmd/opstool -smoke -render gdi
```
