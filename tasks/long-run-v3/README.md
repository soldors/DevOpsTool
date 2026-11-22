# DeepSeek 与 GLM · 第 51–80 轮

DeepSeek 执行 **D51–D80**，GLM 执行 **G51–G80**。两条路线均已交付，经 Codex 联合评审后合并。共同基线 `78f54a3` 包含上批集成提交 `038f2af`。 [本批联合评审](integration-review.md) · [上批联合评审](../long-run-v2/integration-review.md)

| Agent | 一次复制的提示词 | 30 轮任务单 | 隔离目录 |
| --- | --- | --- | --- |
| DeepSeek | [DeepSeek 提示词](prompt-deepseek.txt) | [D51–D80 原生界面与接线](deepseek-plan.md) | `D:\Codes\DevOpsTool\.cache\long-run-v3\deepseek-ui` |
| GLM | [GLM 提示词](prompt-glm.txt) | [G51–G80 服务与协议](glm-plan.md) | `D:\Codes\DevOpsTool\.cache\long-run-v3\glm-services` |

在对应 agent 中打开表里的隔离目录，把提示词全文作为一条消息发送。任务连续执行，各自完成全部 30 轮后结项。缺少 Win7 镜像、RDP、输入法或授权测试库时，将相应验收记为待验，继续独立轮次。工作中断时从同一工作目录的 `PROGRESS.md` 和本地 Git 状态恢复。

DeepSeek 负责受保护 API 原生入口、真实 SSH 终端和 SFTP 交互，并按字体、图标、IME、键盘、DPI 规范消化实机缺项。GLM 负责凭据保护、协议生命周期、取消、文件提交、审计和真库回归。双方按 [协作契约](integration-contract.md) 独立开发。

各自提交 `PROGRESS.md`、`FINAL.md`、`INTEGRATION.md` 和证据，参照 [报告模板](report-template.md)。两份报告交齐后，Codex 统一评审、修复、联调和合并。
