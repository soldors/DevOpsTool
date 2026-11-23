# v12 · 双 Agent 交付与实机收口

日期 2026-11-24。产品代码起于 `9adbbdf64cc5a532568c3bb4a609cc6591a4ceed`，`v12-ui-baseline` 在该提交上增加 v12 派发文件。两线各五包，每包 50 轮，各 250 轮，可并行推进。 [v11 联审](../long-run-v11/integration-review.md)

| Agent | 隔离工作树 | 分支 | 一次复制完整提示词 |
| --- | --- | --- | --- |
| DeepSeek | `D:\Codes\DevOpsTool\.cache\long-run-v12\deepseek-ui` | `v12-deepseek` | [总提示词](prompt-deepseek.txt) |
| GLM / ZCode | `D:\Codes\DevOpsTool\.cache\long-run-v12\glm-modules` | `v12-glm` | [总提示词](prompt-glm.txt) |

| 任务包 | Agent | 轮次 | 主题 | 上一包 | 入口 |
| --- | --- | --- | --- | --- | --- |
| V1201 | DeepSeek | D1461–D1510 | 实验 UIA 焦点、读屏与窗口退出 | 共同基线 | [逐轮任务](V1201.md) · [单包提示词](prompt-V1201.txt) |
| V1202 | GLM / ZCode | G1461–G1510 | API 实际窗口、保护门禁及保存重开 | 共同基线 | [逐轮任务](V1202.md) · [单包提示词](prompt-V1202.txt) |
| V1203 | DeepSeek | D1511–D1560 | 中文 IME、原生弹窗与焦点恢复 | V1201 | [逐轮任务](V1203.md) · [单包提示词](prompt-V1203.txt) |
| V1204 | GLM / ZCode | G1511–G1560 | SSH/SFTP 真实前台下载与收尾 | V1202 | [逐轮任务](V1204.md) · [单包提示词](prompt-V1204.txt) |
| V1205 | DeepSeek | D1561–D1610 | SQL 真库执行恢复与 CSV 文件验收 | V1203 | [逐轮任务](V1205.md) · [单包提示词](prompt-V1205.txt) |
| V1206 | GLM / ZCode | G1561–G1610 | 审计追踪、事件持久化和系统剪贴板 | V1204 | [逐轮任务](V1206.md) · [单包提示词](prompt-V1206.txt) |
| V1207 | DeepSeek | D1611–D1660 | 原型还原、Win7 窗口与重绘缺陷收口 | V1205 | [逐轮任务](V1207.md) · [单包提示词](prompt-V1207.txt) |
| V1208 | GLM / ZCode | G1611–G1660 | 连接资产、真实连接测试与迁移回滚 | V1206 | [逐轮任务](V1208.md) · [单包提示词](prompt-V1208.txt) |
| V1209 | DeepSeek | D1661–D1710 | Windows 发布候选与 SQL 端到端终验 | V1207 | [逐轮任务](V1209.md) · [单包提示词](prompt-V1209.txt) |
| V1210 | GLM / ZCode | G1661–G1710 | 六模块联合验收、故障恢复与交付 | V1208 | [逐轮任务](V1210.md) · [单包提示词](prompt-V1210.txt) |

## 收件

本轮的实际收件、代码复核和实机缺项见 [v12 联审](integration-review.md)。

- 每五轮提交证据和台账后，运行 `pwsh -NoProfile -File .\tasks\long-run-v12\status.ps1 -Package V1201 -RequireCheckpoint`。第一组先通过，后续每组按同样方式校验。
- 每包 end 后使用 `-Package V1201 -RequireComplete`。验单线使用 `-Agent DeepSeek -RequireComplete` 或 `-Agent GLM -RequireComplete`。验全部十包只传 `-RequireComplete`。
- 真实目标缺失按 `PARTIAL` 记录。Agent 完成后，Codex 对原始收件、实测与产品代码分别联审，两线交齐后合并。 [边界和证据格式](contract.md)
