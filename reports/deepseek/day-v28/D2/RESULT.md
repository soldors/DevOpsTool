# D2 · 从详情到复制的记录归属 · RESULT

Status: PASS

Evidence: INJECT|checks/D2-rowidentity.log

## 结论

- **结果行记录归属已稳健（产品 5bdd45c，day-v26 经审改进）**：结果行命中携带 `resultRow{snapshot 快照指针, sessionID, sourceIndex 原始行下标}`；`dispatch("row")` 校验 **moduleSQL + 非连接选择/关窗提示 + resultTab==0 + result==statusDone + `a.resultRow.snapshot == s.result` + sessionID 匹配 + 页号匹配 + `order[a.n]==a.resultRow.sourceIndex`** 才应用，否则安全失效。
- 逐项复核（INJECT，4 PASS）：
  - `TestD28RowApplySameSnapshot`：同快照同 sourceIndex → 正常选中+详情。
  - `TestD28RowStaleAfterSwap`：换代(新快照指针) → **旧行动作失效**（不误开）。
  - `TestD28RowSourceIndexMismatch`：sourceIndex 与可见顺序不符(排序/筛选) → 失效。
  - `TestD28CopyAttribution`：复制按当前可见顺序取原值，**NULL≠空串、含换行/长中文补充平面**（`rowOriginal`，格式不变）。
  - 复用 `TestD56RowOriginalPreservesDistinction`。
- 结论：详情/复制在换快照、切会话、筛掉行、排序后旧动作安全失效，活动记录可复制完整原值；无产品缺陷需修（现有 `resultRow` 身份机制已覆盖，强于 day-v26 首行指纹）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成结果。

## 已验（INJECT，`checks/D2-rowidentity.log`，5 PASS）

- 见上。

## 记录归属口径

- 行动作绑定不可变结果快照指针 + 会话 + 原始行下标(`sourceIndex`)；缺页/排序/筛选使可见顺序变化时 `order[a.n]!=sourceIndex` → 失效；复制走 `visibleRowOrder` 取 `sourceIndex` 原值（格式不变）。回焦（详情关闭）由 interaction inspector-close 逻辑（day-v24/v26）保证。

## 参考（R03 行导航、R05 结果）

- 参考 R03 行身份/可见索引；采纳：快照+会话+原始行下标三方绑定，失效旧动作。实际采用点：`cmd/opstool/paint_grid_windows.go`（resultRowHit 登记）、`interaction_windows.go`（case "row" 身份校验）、`result_cell_windows.go`（rowOriginal）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28RowApplySameSnapshot|TestD28RowStaleAfterSwap|TestD28RowSourceIndexMismatch|TestD28CopyAttribution|TestD56RowOriginalPreservesDistinction' -v   # 0，5 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（现身份机制已正确）。新增 `cmd/opstool/ui_v28_sql_rowidentity_windows_test.go`（4 用例）。

## 增量（day-v28 批次2 · Codex 复现补修）

Codex 复现：打开结果详情，按下「复制本行原值」按钮后、释放前把当前结果替换为新快照并重绘；释放(`onMouseUp`)后 `copyResultRowAction` 读**当前(新)快照**内容写入。根因：`onMouseUp` 只记忆 `row` 的 pressedResultRow，复制按钮按下无归属校验。**修复**：`onMouseDown` 对 `result-copy-row` 记录 `{会话 id, 快照指针, 选中源行 sourceIndex}`；`onMouseUp` 复制分支校验当前会话/快照指针/源行一致才写入，否则失效无写入。

Evidence: INJECT|checks/D2-increment.log

- `TestD28CopySwapBetweenPressRelease`：按下复制→换代(新快照)→释放 → **无写入**(writes=0)（修前会写新快照）。
- `TestD28CopyNormalClickWrites`：同记录按下→释放 → 写 1 次、内容=ROW1。
- `TestD28CopyCtrlCAndEnter`：Ctrl+C 与复制按钮 dispatch 各写 1 次（同一记录正常）。

命令：`go test ./cmd/opstool/ -run 'TestD28CopySwapBetweenPressRelease|TestD28CopyNormalClickWrites|TestD28CopyCtrlCAndEnter' -v`（exit 0，3 PASS）。
源码：`cmd/opstool/native_windows.go`（pressedCopy 字段）、`cmd/opstool/interaction_windows.go`（onMouseDown 记录 / onMouseUp 校验）；新增 `cmd/opstool/ui_v28_sql_copy_mouseinc_windows_test.go`。
