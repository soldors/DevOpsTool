# DeepSeek 与 GLM · 各 30 轮续作

沿用前一批 20 轮编号。DeepSeek 执行 **D21–D50**，GLM（GML）执行 **G21–G50**。本批共 60 轮，已结项并完成本地集成。两个隔离仓库及上批证据继续留作复核。 [联合评审与集成](integration-review.md)

| Agent | 一次复制的提示词 | 30 轮任务单 | 本机隔离目录 |
| --- | --- | --- | --- |
| DeepSeek | [DeepSeek 提示词](prompt-deepseek.txt) | [D21–D50 原生工作台](deepseek-plan.md) | `D:\Codes\DevOpsTool\.cache\long-run-v2\deepseek-ui` |
| GLM | [GLM 提示词](prompt-glm.txt) | [G21–G50 服务与协议](glm-plan.md) | `D:\Codes\DevOpsTool\.cache\long-run-v2\glm-services` |

在对应 agent 中打开表内目录，将该提示词全文作为一条消息发送。两条线可同时执行。每轮完成后落地进度和证据，继续下一轮。遇到外部环境缺项时先验证可运行部分，保留具体待验记录并推进独立轮次。如果长会话中断，用同一个隔离仓库和 `PROGRESS.md` 从首个未闭合轮次恢复。

## 工作边界

- **DeepSeek** 交付遵守原型与设计规范的 GDI 原生 UI，先验证防闪烁和 SQL 回归，再完成 API 编辑与真实匿名 API、SSH 会话和 SFTP 交互。按契约验证模拟与真实接线。
- **GLM** 验证现有服务并推进 API 凭据和生命周期、SSH 信任与会话、SFTP 目录和下载，再补 PostgreSQL 与持久化回归。保留现有调用，提供兼容扩展与集成说明。
- **Codex** 维护公共规范和最终接线，先收齐两条线的结项报告，再统一 review、修复、联调、裁决和合并。 [协作契约](integration-contract.md)

每条线路提交 `PROGRESS.md`、`FINAL.md`、`INTEGRATION.md` 和可复核证据。交付按 [报告模板](report-template.md) 记录 30 个轮次，明确哪些在目标 Windows 版本实测。上一批材料见 [前 20 轮](../long-run/README.md) 与 [联合评审](../long-run/review-20261122.md)。
