# D29 · 两会话关闭时迟到的终态 · RESULT

Status: PASS

Evidence: INJECT|checks/D29-lateclosed.log

## 结论

- 两会话迟到终态隔离（`ops_windows.go onRunEvent` 归属 + `interaction_windows.go removeQuerySession`，共享执行入口只读验证，未改）：
  - 会话 A 取消并 `removeQuerySession` 关闭后，A 的迟到终态（`sessionID=A, runID=run-A`）经 `onRunEvent` 归属校验被忽略，**不影响会话 B** 的：状态(statusRunning)、RunID(run-B2)、结果(rows)、草稿(SELECT B)、历史(长度不变)、runningSession 不成为已关闭 A（`TestD29LateTerminalAfterClose`）。
- 结论：关闭会话的迟到 RunID 不改变另一标签的按钮/草稿/结果/历史归属——正确（`lateEventBelongsTo` 按 sessionID+runID 归属）。执行入口归 Core（未改）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；mock 回投。

## 已验（INJECT，`checks/D29-lateclosed.log`，1 PASS）

- A 关闭后迟到终态不改 B 状态/结果/草稿/历史/runningSession。

## 口径

- `onRunEvent` 以 `lateEventBelongsTo(e.sessionID,e.runID,s.id,s.runID)` 归属；关闭会话（已从 sessions 移除）迟到事件不匹配当前会话 → 忽略。`removeQuerySession` 后 active 合法。

## 参考（R05 执行生命周期/会话）

- 参考会话终态归属；采纳：sessionID+runID 归属、关闭会话迟到事件丢弃。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD29LateTerminalAfterClose' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（归属正确；执行入口归 Core）。新增 `cmd/opstool/ui_v28_sql_lateclosed_windows_test.go`（1 用例）。
