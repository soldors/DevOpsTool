# D1 · SQL 结果区键盘路由 · RESULT

Status: PASS

Evidence: INJECT|checks/D1-resultkeys.log

## 结论

- **复现并修复**结果区上下键**焦点串扰**缺陷（`result_cell_windows.go onResultRowKey` + `paint_grid_windows.go`，本线所有权—SQL 结果区按键）：
  - **修前**：`onResultRowKey` 只要 moduleSQL + resultTab==0 + result 存在即处理 Up/Down **不看焦点** → 焦点在查找框/资源搜索/结果筛选（文本输入）或侧栏 browse 时，上下键误移动结果行选择。
  - **修后**：加守卫——`d.inputTarget().field.kind != ""`（文本输入）或焦点在侧栏导航（`browse/catalog-item/object/catalog-up/catalog-page/sql-obj-search`）时 `return false`，不抢上下键；空结果/非结果页返回 false 无虚假选中。
  - **网格可 Tab 焦点位**：`paintGrid` 为结果网格 body 区登记单一 `addFocus(act("result-grid"))` 焦点区（避开表头排序命中），使键盘可经自然 Tab 进入结果区后由上下键移动选择。
- **实测（INJECT，5 PASS）**：
  - `TestD28RowKeyBlockedInTextInput`：`sql-find-input`/`sql-obj-search`/`filter` 焦点 → 上下键不动结果行、selected 不变。
  - `TestD28RowKeyBlockedInSidebar`：`browse` 焦点 → 不动结果行。
  - `TestD28RowKeyMovesUnderGridFocus`：网格焦点 → Down 选 0、再 Down 选 1、Up 回 0。
  - `TestD28RowKeyEmptyOrOtherTab`：空结果/非结果页 → 不处理、无选中。
  - 复用 `TestD56KeyboardRowSelection`（原键盘行选择未回归）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI；合成结果。

## 已验（INJECT，`checks/D1-resultkeys.log`，5 PASS）

- 见上：输入/侧栏隔离、网格焦点移动、空/非页无选中、原键盘回归。

## 修复前后

- 修前：任意 SQL 结果页上下键误动结果行（输入框/侧栏焦点时）。
- 修后：仅网格/无输入焦点时上下键移动结果行；网格成为可 Tab 焦点位。

## 边界

- 原生 Scintilla（子窗）键直接进 Scintilla 子窗，不经父 onKeyDown；自绘输入（查找/搜索/筛选）经 `inputTarget` 守卫隔离；分栏上下键、IME 键保留（未改）。

## 参考（DevTools R03 行导航/R05 编辑器）

- 参考 R03 行导航（可见索引/行选择）与焦点隔离；采纳：网格单一焦点位 + 输入/侧栏不抢导航键。实际采用点：`cmd/opstool/result_cell_windows.go onResultRowKey`、`paint_grid_windows.go paintGrid`（result-grid 焦点位）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28RowKeyBlockedInTextInput|TestD28RowKeyBlockedInSidebar|TestD28RowKeyMovesUnderGridFocus|TestD28RowKeyEmptyOrOtherTab|TestD56KeyboardRowSelection' -v   # 0，5 PASS
```

## 源码改动（本线所有权—SQL 结果区按键）

- `cmd/opstool/result_cell_windows.go`：`onResultRowKey` 加输入/侧栏焦点守卫。
- `cmd/opstool/paint_grid_windows.go`：结果网格登记 `result-grid` 单一焦点区。
- 新增 `cmd/opstool/ui_v28_sql_resultkeys_windows_test.go`（4 用例）。

## 增量（day-v28 批次2 · Codex 复现补修）

Codex 复现：导出按钮聚焦时从 `onKeyDown(vkDown)` 进入，当前代码把行从「未选中(-1)」改为第 0 行。根因：上一版守卫仅黑名单文本输入/侧栏，未拦导出/分页等其它焦点。**修复**：改为**白名单**——仅当焦点为 `result-grid`/`row`/`result-copy-row` 或无可定位焦点(鼠标选行后) 时处理上下键；导出、分页、筛选、主题/设置、确认层等其它焦点一律不触发。回归 Tab 进入网格、输入焦点、鼠标选行、复制按钮焦点。

Evidence: INJECT|checks/D1-increment.log

- `TestD28IncExportFocusNoRowMove`：导出焦点 + vkDown → 不处理、selected 保持 -1（修前会置 0）。
- `TestD28IncPageFocusNoRowMove`：分页焦点 → 不处理、selected 不变。
- `TestD28IncMouseSelectedThenKey`：无定位焦点(鼠标选 2)+Down → 移到 3（正常）。
- `TestD28IncCopyButtonFocusAllows`：复制按钮焦点 → Down 选 0（结果区内允许）。

命令：`go test ./cmd/opstool/ -run 'TestD28IncExportFocusNoRowMove|TestD28IncPageFocusNoRowMove|TestD28IncMouseSelectedThenKey|TestD28IncCopyButtonFocusAllows' -v`（exit 0，4 PASS）。
源码：`cmd/opstool/result_cell_windows.go onResultRowKey`（白名单守卫）；新增 `cmd/opstool/ui_v28_sql_resultkeys_inc_windows_test.go`。
