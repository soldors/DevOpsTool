# D4 · 回环 SQL 双目标与迟到事件 · RESULT

Status: PASS

Evidence: INJECT|checks/D4-dual-target-tests.log
Evidence: LOOPBACK|checks/D4-loopback.log

## 结论

- 在不改共享 `onRunEvent` / `app_windows.go` 的前提下，用既有 UI 事件入口驱动，复现并验证了**双目标可重放时序**：两标签 A/B 各自 RunID；B 先完成；A 取消后重跑为新 RunID；A 旧 RunID 的迟到终态被 `lateEventBelongsTo` 丢弃，不污染 A 新运行、不影响已完成 B。属 INJECT（纯事件模型）。
- 底层真库支撑以 LOOPBACK 实测（WideAndRetry 覆盖宽表+重试、Ping），证明回环双目标与重试可达。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1。
- 回环：嵌入式 PostgreSQL 16（`OPSTOOL_PG_LIVE=1`），可建两隔离目标（orders-prod / inventory-staging 已在新会话默认构造）。

## 关键事实与可重放时序（`checks/D4-dual-target-tests.log`，4 PASS）

`TestD4DualTargetLateEventsIsolated`：
1. A(run-A, running)、B(run-B, running)。
2. B 完成事件 → B=Done/runID="" ；A 仍 Running/run-A（互不影响）。
3. A 进入 Canceling → A 取消终态(run-A) → A=Canceled/runID=""。
4. A 立即重跑 → A(run-A2, running)。
5. A **旧 run-A 迟到 Done**（带 STALE 行）→ 被丢弃；A 仍 Running/run-A2，B 仍 Done。
6. A run-A2 正常 Done（FRESH 行）→ A=Done，结果为 FRESH（非 STALE）；B 仍 Done。

`TestD4RunIdOwnershipMatrix`：归属判定矩阵——同会话同 run 归属；同会话旧 run / 不同会话 / 当前空 run 一律不归属。

复用既有：`TestRunEventsKeepCancellationAndIgnoreDuplicateTerminal`（取消保留 + 重复终态忽略）、`TestV903LateEventOwnership`（会话/runID 归属）。

## 两套 SessionID/RunID 与终态归属

- 会话 A：SessionID=sessions[0].id，RunID 序列 run-A（→canceled）→ run-A2（→done）；终态唯一 done(FRESH)。
- 会话 B：SessionID=sessions[1].id，RunID run-B（→done）；不受 A 任何事件影响。
- 迟到 run-A 终态被丢弃，`onRunEvent` 内 `lateEventBelongsTo` 返回 false 直接 return。

## 预期 vs 实际

- 预期：迟到旧事件不串页、不改他人、每 RunID 唯一终态。实际：如上全部满足，测试断言通过。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD4DualTargetLateEventsIsolated|TestD4RunIdOwnershipMatrix|TestRunEventsKeepCancellationAndIgnoreDuplicateTerminal|TestV903LateEventOwnership' -v   # exit 0，4 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run 'TestLiveLoopbackWideAndRetry|TestLiveLoopbackPing' -count=1 -v                                          # exit 0，2 PASS
```

## 源码改动

- 仅新增 owned 测试 `cmd/opstool/ui_v14_sql_dualtarget_windows_test.go`（2 用例）；不改产品行为、不改共享入口。无共享 diff 需交 Codex。

## 备注

- “连接回收/关窗后连接数下降”与“真实前台确认框”仍属目标环境项（见 D1/FINAL 缺项）；本项以可重放事件时序与真库重试为独立实证价值。
