# D2 · 查找与执行后的编辑器状态 · RESULT

Status: PASS

Evidence: INJECT|checks/D2-findexec-state.log

## 结论

- 经**真实 Scintilla 子窗**验证查找高亮与用户主动选区优先级、执行后编辑器状态（`ui_v6_sql_find_windows.go` / `ops_windows.go runCurrent`，均本线所有权）：
  - **用户主动选区优先**：查找高亮 beta 存在时用户改选 `SELECT 2` 语句 → F5 送达**用户选区语句**（`sqltext.Locate` 复核），且**执行后用户选区 [start,end] 保留**（查找清理经 `findHighlightPane()` 守卫：仅当选区仍等于查找高亮才折叠，用户改选后不折叠）。
  - **查找高亮即当前选区**：F5 送达高亮所在语句（含 `col_beta`），不清坏可恢复视图。
  - **Esc 关闭查找**：恢复原选区方向（含反向 anchor/caret）与光标（承接 day-v24 D3）；执行目标不变。
- 结论：**09b5c08 下行为已正确**——`clearFindSelection`/`findHighlightPane` 对“用户主动选区 vs 查找高亮”的优先级与可恢复视图保护到位，无需产品修复；本项交付真实子窗回归证据。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla（`editor.Load`）+ 隐藏父窗口；默认 GDI。受控适配器 `mockService` 记录会话/RunID（runCurrent 同一入口）。

## 已验（INJECT，`checks/D2-findexec-state.log`，3 PASS）

- `TestD25UserSelectionBeatsFindHighlight`：用户选区优先送达、执行后保留（不被查找高亮覆盖）。
- `TestD25FindHighlightRunsItsStatement`：高亮选区送达其语句。
- `TestD25EscFindRestoresSelection`：Esc 关闭恢复反向选区、目标不变。

## 查找/执行优先级口径

- `findHighlightPane()` 校验 `pane == d.find.pane && 选区端点 == d.find.selection && 文本 == document`，不满足即视为用户已改动 → 不折叠选区；`runCurrent` 用 `pane.Selection()`（当前选区，可能为用户选区）经 `sqltext.Locate` 定位语句 → **用户选择优先**。清理查找时不破坏用户选区/滚动。

## 保留 / 引用前序 + 本轮新增

- 复用 day-v24 D3 查找恢复 + D4 runCurrent。**本轮新增**：真实子窗“用户选区 vs 查找高亮”优先级 + 执行后状态保留 + Esc 恢复的定向回归。

## 缺什么 / 补测

- Foreground real F5/Ctrl+Enter keystroke + real find bar click（需独占前台）；本轮注入层 + 真实子窗覆盖状态逻辑。共享执行入口（Core）如需变更另交 Codex（本线未改 Core）。

## 参考（DevTools R05 编辑器状态/会话）

- 参考 R05 编辑器状态与选择优先级；采纳：**查找高亮仅为派生选区，用户主动选区优先，清理查找不丢可恢复视图**。实际采用点：`cmd/opstool/ui_v6_sql_find_windows.go clearFindSelection/findHighlightPane`、`ops_windows.go runCurrent`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD25UserSelectionBeatsFindHighlight|TestD25FindHighlightRunsItsStatement|TestD25EscFindRestoresSelection' -v   # 0，3 PASS
go vet ./cmd/opstool/   # 0
```

## 源码改动（本线所有权）

- 无产品源码改动（行为已正确）。新增 `cmd/opstool/ui_v25_sql_findexecstate_windows_test.go`（3 用例）。
