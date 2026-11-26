# C3699 · 复现与修复记录
- 复现 1（取消与到达竞态重复终态）：`TestC3686CancelVsArrival` 固定延迟 + 取消，断言终态数=1；修复前可能出现 canceled 后又 succeeded。
- 复现 2（关闭后仍发布成功）：`TestC3687CloseVsPublish` 关闭服务后等待，断言无 succeeded 终态。
- 复现 3（审计泄漏 SQL 正文）：`TestC3676AuditSuccess` 断言审计投影不含 SQL；原始事件的 Snapshot 仅供 UI。
- 复现 4（慢消费者阻塞）：`TestC3689SlowConsumer` 2ms/事件下仍能收到终态且序号单调。


