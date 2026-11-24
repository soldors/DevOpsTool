# D3 · 查找栏保留原始选区、光标和视口 · RESULT

Status: PASS

Evidence: INJECT|checks/D3-find-restore.log

## 结论

- **复现并修复**普通查找结束后的原选区方向、光标和视口恢复问题（`ui_v6_sql_find_windows.go`，本线所有权）：
  - **修前缺陷**：`sqlFindOpen` 仅存 `Selection()`（归一化 start<end）；`finishSQLFind` 仅 `if start<end { SetSelection(start,end) }`（且用归一化端点）：
    - **反向选区**经查找关闭后**变正向**（anchor/caret 方向丢失）；
    - **无初始选区**（caret）时 `start==end` 不恢复 → **光标停在查找命中**；
    - **视口**不恢复。
  - **修后**：`sqlFindOpen` 用 `SelectionEndpoints()` 保存 **anchor,caret（保方向）** + `FirstVisibleLine`（`findState.originalScroll`）；`finishSQLFind` 在**同一文档 & 原查找高亮仍归属**（`clearFindSelection()` 为真，即用户未改选区）时恢复：`anchor==caret → SetCaret`（回原位）、否则 `SetSelection(anchor,caret)`（保反向/正向）、并 `SetFirstVisibleLine`（恢复视口）。
- **实测（真实 Scintilla 子窗，5 PASS）**：
  - `TestD24FindRestoreReverseSelection`：反向选区(9,5) 经查找关闭后分别恢复为 **(9,5) 反向**（方向保持）。
  - `TestD24FindRestoreCaretNoSelection`：无选区(caret=0) → 关闭后回到 0，**不停在查找命中**。
  - `TestD24FindRestoreViewport`：首可见行 20 → 关闭后恢复 20。
  - `TestD24FindNoOverrideUserChange`：查找期间用户改选区 → **不覆盖用户改动**（`clearFindSelection` 仅当选区仍等于查找高亮才恢复）。
  - `TestD24OldLogicReproducesLoss`：**修前逻辑把反向(9,5)恢复成正向(5,9)**（复现方向丢失）；修后保反向。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla（`editor.Load`）+ 隐藏父窗口；默认 GDI。

## 已验（INJECT，`checks/D3-find-restore.log`，5 PASS）

- 见上：反向保方向、无选区光标回原位、视口恢复、用户改动不覆盖、修前方向丢失复现。

## 修复前后

- 修前：反向→正向；无选区→光标留查找命中；视口不恢复。修后：方向/光标/视口恢复，且仅在同文档+高亮仍归属（用户未改）时恢复，保护用户后续修改。

## 参考（DevTools R05 会话/编辑器状态）

- 参考 R05 编辑器状态与查找归属；采纳：**保存 anchor/caret 方向 + 首可见行，关闭仅在原高亮仍归属时恢复，不覆盖用户改动**。实际采用点：`cmd/opstool/ui_v6_sql_find_windows.go sqlFindOpen/finishSQLFind`，Scintilla `SelectionEndpoints/SetSelection/SetCaret/SetFirstVisibleLine`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD24FindRestoreReverseSelection|TestD24FindRestoreCaretNoSelection|TestD24FindRestoreViewport|TestD24FindNoOverrideUserChange|TestD24OldLogicReproducesLoss' -v   # 0，5 PASS
go vet ./cmd/opstool/   # 0
```

## 源码改动（本线所有权）

- `cmd/opstool/ui_v6_sql_find_windows.go`：`findState` 加 `originalScroll`；`sqlFindOpen` 保存 anchor/caret+首可见行；`finishSQLFind` 保方向/光标/视口恢复（同文档+高亮归属守卫）。
- 新增 `cmd/opstool/ui_v24_sql_findrestore_windows_test.go`（5 用例）。
