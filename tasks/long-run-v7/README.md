# v7 · 双 Agent 五包长任务

从已合并源码 `3af517a` 和共同任务基线 `v7-ui-baseline` 启动。DeepSeek 与 GLM 各五包、每包 30 轮，共 300 轮。以 [v6 联审](../long-run-v6/integration-review.md)的真实入口为起点，按 [DevTools 实现对照](devtools-reference.md)逐包借鉴已有成熟做法。

| 路线 | 工作树 | 分支 | 一次发送 |
| --- | --- | --- | --- |
| DeepSeek | `D:\Codes\DevOpsTool\.cache\long-run-v7\deepseek-ui` | `v7-deepseek` | [五包总提示词](prompt-deepseek.txt) |
| GLM / ZCode | `D:\Codes\DevOpsTool\.cache\long-run-v7\glm-modules` | `v7-glm` | [五包总提示词](prompt-glm.txt) |

两条线可并行开始。每个 Agent 收到一份总提示词后按本线五包顺序连续执行。单包提示词供单包补跑或恢复使用。

| 包 | Agent | 轮次 | 主题 | 前置 | 文件 |
| --- | --- | --- | --- | --- | --- |
| V701 | DeepSeek | D411–D440 | SQL 对象树局部刷新与分页恢复 | 共同基线 | [逐轮任务](V701.md) · [单包提示词](prompt-V701.txt) |
| V702 | GLM / ZCode | G411–G440 | API 草稿归属与请求编辑 | 共同基线 | [逐轮任务](V702.md) · [单包提示词](prompt-V702.txt) |
| V703 | DeepSeek | D441–D470 | SQL 结果导航与 CSV 快照一致性 | V701 | [逐轮任务](V703.md) · [单包提示词](prompt-V703.txt) |
| V704 | GLM / ZCode | G441–G470 | SSH 会话退出与 SFTP 下载回收 | V702 | [逐轮任务](V704.md) · [单包提示词](prompt-V704.txt) |
| V705 | DeepSeek | D471–D500 | Scintilla 查找选区、键盘和中文 IME | V703 | [逐轮任务](V705.md) · [单包提示词](prompt-V705.txt) |
| V706 | GLM / ZCode | G471–G500 | 追踪、审计长列表与详情稳定性 | V704 | [逐轮任务](V706.md) · [单包提示词](prompt-V706.txt) |
| V707 | DeepSeek | D501–D530 | 原生无障碍最小验证 | V705 | [逐轮任务](V707.md) · [单包提示词](prompt-V707.txt) |
| V708 | GLM / ZCode | G501–G530 | 资产编辑、连接测试和保存恢复 | V706 | [逐轮任务](V708.md) · [单包提示词](prompt-V708.txt) |
| V709 | DeepSeek | D531–D560 | 窗口兼容、原型校准和交付验收 | V707 | [逐轮任务](V709.md) · [单包提示词](prompt-V709.txt) |
| V710 | GLM / ZCode | G531–G560 | 非 SQL 交付验收与关窗恢复 | V708 | [逐轮任务](V710.md) · [单包提示词](prompt-V710.txt) |

## 收件和复验

- 在主项目运行 `.\tasks\long-run-v7\status.ps1` 查看起止引用、CSV 记录、证据提交、未验项和文件所有权。自动检查可使用 `-RequireComplete` 确认十包都已交付齐全，PARTIAL 项仍交给联审裁决。
- 两条线按 [交付与文件所有权](contract.md)保留证据和共享接线账单。Codex 在两条线交齐后汇总、接线、联调、复测和本地合并。
