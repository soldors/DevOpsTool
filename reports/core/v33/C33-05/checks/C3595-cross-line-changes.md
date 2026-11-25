# C3595 跨线变更清单

## 生产代码

| 文件与位置 | 变更 | 跨线影响 | 建议接线 |
| --- | --- | --- | --- |
| `internal/core/exec/lifecycle.go:49`、`:54`、`:147` | `Start` 在启动 worker 前同步发布 `connecting`；仅允许空初始态迁移到 `connecting` | UI 会稳定看到 `connecting → running → terminal`，快速查询不再漏首事件；公开签名未变 | Codex/UI 线确认现有事件消费可接受同步首事件；订阅回调仍不得阻塞 |
| `internal/core/sqltext/v33_properties_test.go:20` | 大偏移测试改用平台 `int` 上界 | 仅测试可移植性；`Locate`、字节偏移和选区语义未变 | 无需接线 |

## 新增只读联调夹具

- `internal/adapters/postgres/v33_startup_config_live_test.go:13`：正常资产、错库、断线、角色不符、坏参数。
- `internal/adapters/postgres/v33_permissions_readback_live_test.go:14`：PG15/PG16 角色、只读事务、写拒绝、脱敏。
- `internal/adapters/postgres/v33_lifecycle_live_test.go:21`：成功、空、失败、取消、超时事件矩阵。
- `internal/adapters/postgres/v33_recovery_live_test.go:17`：池复用、断线恢复、目标切换、旧代次丢弃、并发关闭。
- `internal/adapters/postgres/v33_result_export_paths_live_test.go:23`：64 列快照的筛选、精确排序、取消保旧和后续任务。
- `internal/adapters/postgres/v33_resource_metrics_live_test.go:21`：查询、宽表、导出、多任务、故障后稳态指标。
- `internal/adapters/postgres/v33_consumer_contracts_live_test.go:21`：目录身份、语句范围、单元格、导出事件、收尾错误最小观察。
- `internal/core/exec/v33_pressure_test.go:13`、`internal/core/exec/v33_lifecycle_contract_test.go:10`：初始事件与 Start/Close 压力回归。

这些夹具均通过现有公开 Core 入口组合，无新增导出 API、依赖或共享入口修改。

## 未修改的共享边界

- 公共窗口过程、输入分发、全局状态、前台文件对话框、结果网格与剪贴板未修改。
- `go.mod`、`go.sum`、其他线路代码未修改。
- 未推送、合并、部署或分发候选。

## 审核与复用

- Codex 统一审核 `connecting` 初始事件修复及 UI 消费兼容性。
- 下游可复用 `TestV33C3586ConsumerContracts` 的原始观察和 `C3592-candidate-source.md` 的候选台账。
- 候选源码 SHA 为 `c72134ad82aaf1e833cd83b3c73ad69329433ff2`；amd64/x86 冒烟均退出 0。
