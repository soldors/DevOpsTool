# C3345 · PG15.3 / PG16.3 可比结果与权限差异

## 可比结果

| 项目 | PG15.3 | PG16.3 | 结论 |
| --- | --- | --- | --- |
| 最小角色 SELECT | 返回、read-only | 返回、read-only | 一致 |
| 同角色写入 | SQLSTATE 42501、ErrPermission | SQLSTATE 42501、ErrPermission | 一致 |
| 只读事务设置 | `transaction_read_only=on` | `transaction_read_only=on` | 一致 |
| 正常/错误/重试 | 42、Internal、43 | 42、Internal、43 | 一致 |
| 数值/时间/NULL 三行样本 | 摘要 `bab15cf7...4b3` | 同摘要 | 逐字段一致 |
| 10000 行原序 CSV | `40c82510...ab880` | 同摘要 | 一致 |
| 3 行筛选 CSV | `6ca935b9...7fb9` | 同摘要 | 一致 |
| 10001 行截断 | 预览/Outcome 10000、58901 字节 | 同 | 一致 |
| 慢查询取消 | 服务端后端退出、约 22ms | 约 21ms | 语义一致，耗时仅本机样本 |
| 超时重试 | Timeout 后 SELECT 44 | 同 | 一致 |
| 池 PID 复用/断线恢复 | 同 PID 复用；终止后新 PID | 同 | 一致 |

## 权限差异

- 本轮未观察 PG15.3 与 PG16.3 的分类或只读语义差异。
- `v31_ro` 只有显式 SELECT 授权，写入由服务器返回 42501；`v31_none` 无隐藏表权限，返回安全 Permission 摘要。
- Adapter 在 `Target.ReadOnly` 下额外开启只读事务，因此即使超级用户目标也保持 `transaction_read_only=on`。
- 不把“两版本行为一致”外推为所有角色、所有对象权限或生产集群配置；实际权限仍以会话探测和服务器响应为准。

## 证据入口

- `C3301-C3305.jsonl`、`C3306-C3308-C3310.jsonl`：权限、重试、目标绑定。
- `C3311-C3312-C3317-C3318.jsonl`：服务端取消、超时、池恢复。
- `C3321-C3325.jsonl`、`C3327.jsonl`：同数据结果、CSV、截断和环境隔离。
