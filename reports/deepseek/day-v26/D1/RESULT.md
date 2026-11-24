# D1 · 结果复制快捷键与焦点归属 · RESULT

Status: PASS

Evidence: INJECT|checks/D1-copyfocus.log

## 结论

- **复现并修复**结果区 Ctrl+C 复制快捷键**焦点归属**缺陷（`interaction_windows.go`，本线所有权—SQL 结果区按键）：
  - **修前**：Ctrl+C 只要 `moduleSQL && resultTab==0 && selected>=0` 即 `copyResultRowAction()`，**不判断当前焦点**——当用户在**查找框/资源树搜索/结果筛选**输入时按 Ctrl+C，会错误复制结果行并抢占输入焦点/文本复制。
  - **修后**：Ctrl+C 结果复制分支加守卫 **`d.inputTarget().field.kind == ""`**——仅当焦点**不在文本输入**（查找/资源搜索/结果筛选/API 字段）时才复制结果行；输入框聚焦时 Ctrl+C 归输入框/系统处理。
  - 焦点在结果行/无文本输入时，仍按**当前会话+结果**复制选中行原值（`rowOriginal`，NULL/空串口径不变）。
- **实测（INJECT，3 PASS）**：
  - `TestD26CopyFromResultRow`：无文本输入焦点 → `copyResultRowAction` 写剪贴板 **1 次**，文本含「订单甲」。
  - `TestD26CopyBlockedWhenFindFocused`：焦点 `sql-find-input` → `inputTarget().field.kind` 非空 → 守卫阻止结果复制（写入 0）。
  - `TestD26CopyBlockedWhenSearchOrFilterFocused`：`sql-obj-search`/`filter` 焦点 → 守卫阻止（写入 0）。
- 复制文本经注入 `clipboardWriter` 断言实际写入次数与文本；聚焦结果行仍复制当前会话对应行。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI；`clipboardWriter` 注入（不写真实系统剪贴板）。

## 已验（INJECT，`checks/D1-copyfocus.log`，3 PASS）

- 见上：结果行复制 1 次文本正确、查找框/资源搜索/筛选焦点下不复制。

## 修复前后

- 修前：Ctrl+C 无视焦点 → 输入框聚焦时误复制结果行。
- 修后：`inputTarget().field.kind==""` 守卫 → 输入焦点时不复制；结果行焦点仍复制。

## 焦点归属口径

- 文本输入目标由 `inputTarget()` 依据 `hits.focusRect(focusIndex)` 判定（`sql-find-input`/`sql-obj-search`/`filter`/API 字段等）；结果行 `row`/`result-copy-row` 不属文本输入 → 允许复制。真实 Scintilla 编辑器为子窗，键直接进 Scintilla，不经父 `onKeyDown` 结果复制分支。

## 参考（DevTools R05 编辑器/结果、R03 结果区）

- 参考 R03/R05 结果与焦点；采纳：快捷键按当前焦点归属，输入框不抢占结果复制。实际采用点：`cmd/opstool/interaction_windows.go` `onKeyDown` 的 Ctrl+C 结果复制分支（加 `inputTarget` 守卫）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD26CopyFromResultRow|TestD26CopyBlockedWhenFindFocused|TestD26CopyBlockedWhenSearchOrFilterFocused' -v   # 0，3 PASS
go vet ./cmd/opstool/   # 0
```

## 源码改动（本线所有权—SQL 结果区按键）

- `cmd/opstool/interaction_windows.go`：Ctrl+C 结果复制分支加 `d.inputTarget().field.kind == ""` 守卫（函数 `onKeyDown`）。
- 新增 `cmd/opstool/ui_v26_sql_copyfocus_windows_test.go`（3 用例）。
