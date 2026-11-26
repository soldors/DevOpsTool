# C34-02 · FINAL
轮次 C3651–C3700 · start `v34-C34-02-start` = `f1fd0f83`。
## 状态（50/50：47 PASS / 3 PARTIAL / 0 BLOCKED）
- 阶段标记 C3651–C3655：全 PASS
- 错误归类 C3656–C3660：全 PASS
- 时间边界 C3661–C3665：全 PASS
- 显式重试 C3666–C3670：全 PASS
- 目标绑定 C3671–C3675：全 PASS
- 审计投影 C3676–C3680：全 PASS（最小投影 + 脱敏）
- 旧客户端兼容 C3681–C3685：全 PASS
- 竞态与背压 C3686–C3690：全 PASS
- 双版本与压力 C3691–C3695：C3693/C3694 PASS；C3691/C3692 PARTIAL（PG15/PG16 真实实例）；C3695 PARTIAL（-race 需 cgo/gcc）
- 包交接 C3696–C3700：全 PASS
## 产品改动
- `internal/core/exec/diagnostic.go`（上一轮已交付）：阶段、错误分类、可读文案。
- 本轮新增验证面：审计最小投影、旧客户端兼容、竞态/背压确定性用例（`v34_audit_test.go`、`v34_race_test.go`）。
## 证据
`checks/` 各组 `go test -json` 日志；C3691/C3692/C3695 的缺项说明。
## 交给 DeepSeek UI 的接口
- 事件：`core.Event{Kind:EventRun, ID, State, Target, Err, Payload}`；Payload 为 `*exec.Diagnostic`（阶段/行数/截断）或 `*exec.Result`（成功终态）。
- 方法：`Start/Retry/Cancel/ActiveRun`；诊断文案 `diagnosticMessage(kind)` 已内置于 Diagnostic.Message。
- 约束：审计面只用 `runId/state/errorKind/stage/rows/target`，不得读 `Snapshot.SQL`。
