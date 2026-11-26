# C34-02 · 事件时序与诊断交接

## 事件表（终态投影字段）
| 字段 | 说明 | 消费方 |
| runId | 本次运行 ID（冻结） | UI 状态条 / 审计 |
| state | queued/connecting/executing/first-row/completed 或终态 | UI 阶段条 |
| errorKind | core.ErrorKind 分类（address/tls/auth/permission/invalid/canceled/timeout/notfound/internal） | UI 摘要 / 审计 |
| rowsRead / truncated | 已读行数与被截断标记 | UI 结果摘要 |
| target | 冻结目标（assetId/assetName/database） | UI 目标条 |
## 复跑
go test ./internal/core/exec -json -count=1（C3651–C3695 全部用例）
