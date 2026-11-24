# D7 · 消息页和执行状态恢复 · RESULT

Status: PASS

Evidence: INJECT|checks/D7-runstates.log

## 结论

- 执行状态机与恢复（`ops_windows.go onRunEvent` + `runCurrent`，共享执行入口只读验证，未改）：
  - **五类终态**（done/empty/fail/timeout/cancel）：status 正确、runID 清空、`runningSession=-1`（运行按钮复位）、失败类保留结果/消息、历史追加终态（`TestD28RunTerminalStates`）。
  - **失败后恢复**：改草稿 `runCurrent()` → 重新进入运行态（runningSession=会话、status=connecting）（`TestD28RunRecoverAfterFail`）。
  - **迟到终态归属**：当前 run=new 时旧 run-old 终态不改变状态/历史（`lateEventBelongsTo` 守卫）（`TestD28RunLateTerminalIgnored`）。
- 结论：运行/空/失败/超时/取消/恢复的状态恢复与迟到归属正确，无产品缺陷（执行入口归 Core，本线只读回归）。可控制在途终态顺序由 mock 回投（INJECT）覆盖；真实断线/超时属回环/真库另列。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；mock 回投。

## 已验（INJECT，`checks/D7-runstates.log`，3 PASS）

- 见上：五类终态、失败恢复、迟到忽略。

## 口径

- `onRunEvent` 按 sessionID+runID 归属（`lateEventBelongsTo`）；终态 evtResult 清 runID、复位 runningSession、历史追加；失败类保留消息/旧结果快照。

## 参考（R05 执行生命周期）

- 参考执行/终态；采纳：按钮复位、结果保留口径、迟到归属。实际采用点：`cmd/opstool/ops_windows.go onRunEvent`（共享执行入口，未改）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28RunTerminalStates|TestD28RunRecoverAfterFail|TestD28RunLateTerminalIgnored' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（共享执行入口归 Core，未改）。新增 `cmd/opstool/ui_v28_sql_runstates_windows_test.go`（3 用例）。
