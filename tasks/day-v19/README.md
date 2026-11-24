# OpsTool day-v19 白天长任务

day-v18 已联审合入 `7fb145b`，通过双架构全量测试。day-v19 从这条集成线派发，使用 `day-v19-follow-up-base`。两线各 5 个主任务、5 个候补，共 20 项。 [day-v18 联审](../day-v18/integration-review.md)

| 线路 | 分支 | 任务 | 整线提示词 |
| --- | --- | --- | --- |
| DeepSeek | `day-v19-deepseek` | [D1–D10](deepseek.md) | [复制 DeepSeek](prompt-deepseek.txt) |
| GLM / ZCode | `day-v19-glm` | [G1–G10](glm.md) | [复制 GLM](prompt-glm.txt) |

优先修好 UIA 探针再接线，复验 SFTP、API 和关窗的实际前台操作。已有二进制、回环和模拟证据作为起点。DeepSeek 负责 SQL/原生外壳/实验 UIA，GLM 负责非 SQL 模块。共享分发、应用状态、核心服务和构建由 Codex 协调。新文件使用本线 `ui_v19_` 前缀。 [机器所有权](ownership.json) · [指定 HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [界面规范](../../docs/ui-design-spec.md)

## 按证据推进

首项 D1 和 G1 过结构检查后连续执行。同一桌面有用户活动或独占授权不清楚时做候补，只采集自己启动的测试进程。UIA 客户端、显示器缩放、原生输入和真实目标机按实际覆盖范围标注。使用 `PARTIAL` 记录前台、目标机或共享 ABI 等缺项，同时做能完成的部分。

每项独立提交 `reports/<线路>/day-v19/<ID>/RESULT.md` 与实际证据，写清真实环境、动作、退出码或观察值。以下是字段格式，使用本任务提交里新增或更新的实际日志。

```text
Status: PARTIAL
Evidence: LOOPBACK|checks/request.log
```

```powershell
pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1 -Queue day-v19 -Agent DeepSeek -Task D1
pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1 -Queue day-v19 -Agent GLM -Task G1
```

结束时独立提交本线 `FINAL.md`，按任务列实际结论、证据和源码 SHA，需要 Codex 的共享修复给最短复现。

## 联审结果

两线受审回归已合入，UIA 通知与实机补测留存。 [day-v19 联审](integration-review.md)
