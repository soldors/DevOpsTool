# D23 · 运行/取消目标及页状态 · RESULT

Status: PASS

Evidence: INJECT|checks/D23-runcancel.log

## 结论

- 运行/取消/页状态（`ops_windows.go runCurrent/onRunEvent`，共享执行入口只读验证，未改）：
  - 运行 → 触发任务归属会话、RunID 分配；**取消终态**复位 runningSession=-1、清 runID、status=canceled（`TestN30RunCancelPage`）。
  - **旧失败保留**：新一次运行后失败终态正确应用（失败消息保留）。
  - **迟到旧终态**不改变当前状态（`lateEventBelongsTo`）。
  - **换标签**后原会话终态仍归属原会话、其他会话不受影响（`TestN30RunSwitchTabAttribution`）。
- 结论：运行/取消/失败/重试按钮归属与迟到终态隔离正确——基线正确，无产品缺陷（执行入口归 Core）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；mock 执行。

## 已验（INJECT，`checks/D23-runcancel.log`，2 PASS）

- 取消复位/失败保留/迟到忽略、换标签归属。

## 参考（R05 执行生命周期）

- 参考 R05 运行/取消/重试；采纳：终态复位、归属、迟到隔离。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30RunCancelPage|TestN30RunSwitchTabAttribution' -v   # 0，2 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（执行入口归 Core）。新增 `cmd/opstool/ui_night30_sql_runcancel_windows_test.go`（2 用例）。
