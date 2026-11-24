# D10 · 紧凑窗口的多会话导航 · RESULT

Status: PASS

Evidence: INJECT|checks/D10-tabs.log

## 结论

- 多会话标签导航（`native_windows.go cycleTab`、`ui_v9_sql_session_windows.go activeAfterRemove`、`interaction_windows.go removeQuerySession`，本线/共享导航语义验证）：
  - **Ctrl+Tab 环绕**：正向 0→1、末→首、首→末(负向)（`TestD28TabCycleWrap`）。
  - **关闭回落**（`activeAfterRemove(oldActive, removeIdx, newLen)`）：关中间 active=1→1（邻居）；关前台 active=0→0；关末位 active=3→2（前一）（`TestD28TabCloseNeighbourFallback`）。
  - **removeQuerySession** 后会话数-1、active 仍合法；关提示 `queryClosePrompt` 复位可继续（`TestD28TabRemoveKeepsActiveValid`）。
  - 多会话（8 个）短标签名非空、不 panic（`TestD28TabShortLabels`）。
- 结论：活动标签可见、关闭邻居回落、环绕与大/多会话导航基线正确，无产品缺陷。真实紧凑宽度下的标签溢出视觉/最窄短标签与关闭按钮/运行栏可用由既有 tab 宽度公式（按会话名计、max/min 夹取）覆盖（paint 层）；本项以导航语义模型回归。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；模型层（无真实 pane）。

## 已验（INJECT，`checks/D10-tabs.log`，4 PASS）

- 见上：环绕、邻居回落(前/中/后)、remove 有效、多短标签。

## 口径

- `cycleTab` 环绕；`activeAfterRemove(oldActive,removeIdx,newLen)`：oldActive>removeIdx 则 -1，clamp [0,newLen-1]；关标签后激活合理邻居。紧凑宽度标签宽按会话名 + max/min 夹取（paint 层）。

## 参考（R03/R09 标签导航）

- 参考标签导航/溢出；采纳：环绕 + 邻居回落 + 活动可见。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28TabCycleWrap|TestD28TabCloseNeighbourFallback|TestD28TabRemoveKeepsActiveValid|TestD28TabShortLabels' -v   # 0，4 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（导航语义正确）。新增 `cmd/opstool/ui_v28_shell_taboverflow_windows_test.go`（4 用例）。
