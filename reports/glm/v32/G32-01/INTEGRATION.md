# G32-01 INTEGRATION · 集成说明

## 交付物

- `cmd/opstool/ui_v32_modules_v31audit_windows_test.go`：v31 回归套件 40 例移植
  （去重 serve 夹具与 createTestWindow/dirFiles20/mustRead 助手，改用 31 后缀）+
  确定性断连负例（GateSFTPOutput 门禁）。
- `tasks/long-run-v32/drivers/glm/v32-local-g3386.ps1`：LOCAL 层真机驱动
  （隔离目录 / 五模块走查 / 原生下载回环三段）。
- `reports/glm/v32/G32-01/checks/`：E1–E10 十组证据（JSON 事件流 + 真机驱动转录）。
- `reports/glm/v32/G32-01/PROGRESS.csv`：G3351–G3400 共 50 行，Commit 全为真实证据提交 SHA。

## 与旧线的衔接

- 旧 v31 台账（70 行、Commit=HEAD、两套轮次编号）保留于 long-run-v31 工作树作审计历史；
  本包 G3351–G3355 的快照与对照表（G3355-round-xref-table.md）为其唯一权威索引。
- 旧 G31-01 50 行中 19 个测试名全部在移植套件中可复跑；旧行不可机检的 -v 文本日志
  一律以本轮 JSON 事件流重出。

## 后续包依赖

- G32-02 起 start 标签 = 本包 end 标签（v32-G32-01-end）。
- 嵌入 PostgreSQL 回环（OPSTOOL_PG_LIVE=1）在 E5 已验证可用，后续包可直接复用。
- 关停主题统一复用主线 `TestNight30G59CloseAuditsLiveTransfers` 与
  `TestNV32G59CloseAuditTempFiles`（E10 已验证）。

## 机检

- 每五轮 `status.ps1 -RequireCheckpoint` 退出 0，最终 50/50：
  `G32-01: CHECKPOINT 50/50 PASS=50 PARTIAL=0 BLOCKED=0`
