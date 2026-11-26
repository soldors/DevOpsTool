# C34-02 执行阶段诊断与显式重试消费说明

状态：消费契约先行，具体实现与证据在 C34-02/C3651–C3700 提交。现有执行入口与状态机不因此文档改变。

## UI 消费模型

- 继续用 `core.Event.ID` 作为 `RunID`，用 `SessionID + Generation` 丢弃旧会话事件。现有事件字段见 `internal/core/events.go:31`；现有状态迁移见 `internal/core/states.go:27`。
- 新增诊断放在 `EventRun.Payload` 的 `*exec.Diagnostic`，不新增全局 `EventKind`，不改变旧状态字符串。旧客户端可继续忽略载荷。
- `Diagnostic.Stage` 固定为 `queued | connecting | executing | first-row | completed`。连接与执行沿用现有 `connecting/running` 状态；首批数据是同一 `running` 状态下的诊断，不伪造状态迁移。
- `Diagnostic` 最小字段：`runId`、`stage`、`attempt`、`retryOf`、`elapsedNanos`、`rowsRead`、`truncated`、`errorKind`、`message`。时间以服务端单调时长为准，UI 不拿事件到达时刻反推阶段耗时。
- 错误文案只使用已脱敏摘要；不包含密码、完整 DSN、凭据引用值或 SQL 参数值。稳定的 `ErrorKind` 决定提示与可重试性，服务器原文仅保留在既有受限错误通道。
- 成功终态继续返回 `*exec.Result`，诊断字段挂在结果内；失败/取消/超时终态返回诊断载荷。每 RunID 恰好一个终态。

## 显式重试

- 重试只能由用户动作调用 `exec.Service.Retry`，并引用已结束的 `previousRunID`；服务用该记录冻结上一次请求作为基线。
- 每次重试调用 `Start` 创建新的 `RunID`，`attempt` 从 1 开始，`retryOf` 指向旧 ID。网络恢复、认证恢复、超时后、改选区和用户取消后再运行都不复用旧任务或旧终态。
- 活动任务仍遵守全局单任务规则。重试不得静默发生、不得把旧结果直接标成成功，也不得在后台自动重试。
- 目标、数据库、权限和 SQL 在每次 Start 时重新冻结；运行期编辑资产不能改写旧诊断归属。

## 消费示例

```go
id, err := svc.Start(ctx, req) // 首次执行
// 用户看到失败终态后明确点击重试：
retryID, err := svc.Retry(ctx, id, retryReq)
if err == nil && retryID == id { /* 不应发生：新任务必须新 ID */ }
```

## 当前基础与待实现

- 请求冻结与同步执行：`internal/core/exec/service.go:21`、`internal/core/exec/service.go:82`。
- 异步事件及取消：`internal/core/exec/lifecycle.go:24`。
- PostgreSQL 错误分类与脱敏：`internal/adapters/postgres/errors.go:15`。
- DevTools R05 `internal/modules/sql_query/query_timeout.go:44` 的 `beginTabRun` 与 `internal/modules/sql_query/query_timeout.go:73` 的 `releaseTimedOutRun`：超时任务与标签运行 epoch 绑定；本契约以 RunID 和 Generation 落实同一边界。
- 首批数据需要驱动可选进度回调；不支持回调的旧 runner 必须仍可执行，只是不发布 `first-row`。
