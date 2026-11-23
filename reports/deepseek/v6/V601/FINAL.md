# V601 · SQL 对象浏览与连接选择闭环 · FINAL（D261–D290）

## 摘要

- 工作树：`D:\Codes\DevOpsTool\.cache\long-run-v6\deepseek-ui`，分支 `v6-deepseek`
- 起始：`v6-V601-start` = `8ae23c8`（= `v6-ui-baseline`，`c494e38` 为祖先）
- 结论：30 轮全部执行，PASS 30 / PARTIAL 0 / BLOCKED 0（真实库/IME/读屏与文本输入路由的跨线接线标为待实机/待接线，不影响本线处理器与绘制通过）。

## 主要实现（本线可独立测试）

- **对象搜索闭环**（D262–D265）：`ui_v6_sql_objactions_windows.go` 提供 `sqlObjSearchAppend/Backspace/Clear`、`sqlObjVisibleAssets`、`sqlObjSearchHasResults`、`sqlObjObjectMatches`、`sqlObjSearchScopeNote`；`paintSidebar` 把搜索框登记为焦点命中 `sql-obj-search`、有文本时显示清除按钮 `sql-obj-search-clear`、无匹配时显示明确空态与「未加载服务端对象」范围说明。搜索范围 = 已加载资产 + 已展开 catalog。
- **连接选择下拉**（D271–D274）：`ui_v6_sql_connpicker_windows.go` 新增连接下拉（`conn-open` 打开、`conn-pick` 选择、`conn-close` 关闭），逐项展示环境点、驱动/库、只读徽标与长名省略；选择后绑定执行目标、重置结果与视图；运行中冻结拒绝切换。工具栏新增下拉按钮，现有 `conn` 选择器保持兼容。

## 逐轮状态（PASS 30）

见 `PROGRESS.csv`。要点：基线核对(D261)、搜索输入/清除/空态/范围(D262–D265)、视觉统一与折叠搜索组合(D266–D267)、长名/滚动坐标/小窗125%(D268–D270)、未绑定→绑定与浏览选择/项信息/冻结/浏览vs目标(D271–D275)、过期与分页/焦点/详情归属/观测边界/中文搜索/重绘/键盘/删失恢复/两标签/探针/锚点/只读冻结/归档(D276–D290)。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` | 0 | 通过 |
| `go vet ./...` | 0 | 通过 |
| `go test ./...` | 0 | 全 ok（0 FAIL；含 9 项 V601 新测） |
| `go test -run TestV601 -v` | 0 | 9 项全 PASS |
| `-smoke -render gdi` | 0 | PASS |
| `-paintprobe` | 0 | PASS（200 空白移动 0 重绘） |
| `-keyboardprobe` | 0 | PASS（SQL 28 焦点区、0 空标签） |

## 机器 / 架构 / 主题 / DPI / 样本

- 本机 Win10.0.26300（Win11 内核）AMD64，Go1.26.1，本机 150%（144 DPI）。
- 截图：`shots/D261-baseline.png`、`D263-searchbox.png`（浅 1440×900@96 模拟）、`D266-dark.png`（深色）、`D270-compact-1000.png`（1000×720）、`D270-dpi125.png`（1200×760@120 模拟，实 1500×950 屏幕上限）。
- 模拟/本机区分：DPI 96/120 为 `-forcedpi` 模拟；本机实跑 GDI/探针。

## 待验 / 待接线（如实）

- **文本输入路由**：`sql-obj-search` 文本框的字符/退格/清除需 Codex 在 `interaction_windows.go` 的 `applyTextToFocus`/`applyBackspaceToFocus`/`dispatch` 接线（`case "sql-obj-search"` 追加、退格分支、`case "sql-obj-search-clear": d.sqlObjSearchClear()`）。本线处理器与绘制已测试通过，未接线前点击搜索框不产生过滤（如实记录）。
- **连接下拉动作**：`conn-open`/`conn-pick`/`conn-close` 由 Codex 在 dispatch 接线到 `d.connPickerOpen()/connPickerChoose(idx)/connPickerClose()`。
- 待实机：真实 PostgreSQL 库对象按需加载、真实 IME、屏幕阅读器。
