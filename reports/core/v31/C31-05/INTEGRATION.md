# C31-05 INTEGRATION · 只读生命周期与 Core 终验接线

## Core 变更面

- 生产代码 0 改动；既有 exec/export/result/connect/browse/PostgreSQL API 和事件分类不变。
- 新增 5 个测试文件，全部位于 Core 所有权范围。
- 未修改公共窗口过程、输入路由、全局状态、依赖、构建配置或审计文件。

## 应用接线

- SQL 会话继续使用 RunID + SessionID + Generation 归属结果；取消只作用于当前 RunID。
- 导出继续使用 TransferID + 同一冻结快照；会话退出取消导出不能改写旧目标。
- `Target.ReadOnly` 与数据库只读事务共同生效；权限摘要必须来自真实会话/服务器响应。
- 数值、时间和 NULL 使用快照 Text/Value 原义，不经 float64 或显示字符串重建。
- 列投影仍传零基快照位置；主应用当前调用见 `cmd/opstool/ops_windows.go:295`，Core 未改窗口。

## 失败与恢复

- replacement 前的取消/失败保持旧目标和零临时文件；replacement 后取消不回滚。
- 写拒绝与取消竞态保留 canceled 终态和驱动 Permission 原因；UI 可同时显示“已取消”和原因。
- 查询超时释放单运行槽后可立即重试；池断线后必须取得新 PID 并确认连接数无泄漏。
- 旧终态晚到只属于旧 RunID；新任务和会话事件不得被旧 ID 覆盖。
- Race 工具链缺项保持 BLOCKED，不用普通并发 PASS 替代。

## Codex 合并与回归

1. 直接合并 5 个测试文件、C31-05 报告和 `checks/rerun-c31-05.sh`。
2. 复跑定向生命周期、全量 Core/PostgreSQL、PG15.3/PG16.3 live、vet、amd64/386 构建和 SHA256。
3. 在 gcc/MinGW/Windows SDK 完整环境补 amd64 Race；386 保持不支持记录。
4. 审计 `sqlPreview` 未落库问题交 GLM/Codex，按 `C3309-audit-handoff.md` 的最小复现处理。
5. 保留整线 `reports/core/v31/FINAL.md` 的实机边界和两项 Race 缺项。

## 验收状态

- `status.ps1 -Package C31-05 -RequireCheckpoint`：50/50，PASS=48、PARTIAL=0、BLOCKED=2。
- 全量 Core/PostgreSQL：14 包、611 个命名测试/子测试通过；vet 无输出。
- live 三组 22 个命名用例通过；复跑脚本实际退出 0、耗时 90 秒。
- Windows amd64/386 构建成功，SHA 与 C31-04 相同。
- 包末 `-RequireComplete` 在 `v31-C31-05-end` 建立后执行；整线 `-Agent Core -RequireComplete` 最后执行。
