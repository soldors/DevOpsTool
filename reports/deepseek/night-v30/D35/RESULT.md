# D35 · 标签溢出 · RESULT

Status: PASS

Evidence: INJECT|checks/D35-taboverflow.log

## 结论

- 标签溢出（`native_windows.go cycleTab` + `ui_v9_sql_session_windows.go activeAfterRemove` + `removeQuerySession`，本线所有权验证）：
  - **Ctrl+Tab 环绕/左右导航**：0→1、末→首、首→末(负向)（`TestN30TabCycle`）。
  - **关闭相邻回落**（oldActive,removeIdx,newLen）：中间→邻居、前台→0、末位→前一（`TestN30TabCloseNeighbour`）。
  - **关闭后活动标签有效**、会话数-1（`TestN30TabRemoveActiveValid`）。
- 结论：批量会话下活动高亮/左右导航/关闭回落正确——基线正确，无产品缺陷（紧凑宽度标签宽按会话名 + max/min 夹取，paint 层）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；模型层。

## 已验（INJECT，`checks/D35-taboverflow.log`，3 PASS）

- 环绕、关闭相邻回落、remove 有效。

## 参考（R03/R09 标签导航）

- 参考标签导航/溢出；采纳：环绕 + 邻居回落 + 活动有效。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30TabCycle|TestN30TabCloseNeighbour|TestN30TabRemoveActiveValid' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_shell_taboverflow_windows_test.go`（3 用例）。
