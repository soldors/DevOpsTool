# v8 · 双 Agent 五包长任务

v7 源码已合并，从 `ae96c89` 上的共同任务标签 `v8-ui-baseline` 开工。每线 5 包、每包 30 轮，共 300 轮。本期重点是 Windows 和原生桌面验收、可用性修复与因环境未验证的流程。 [v7 联审](../long-run-v7/integration-review.md) · [DevTools 源码对照](../long-run-v7/devtools-reference.md)

| Agent | 工作树 | 分支 | 整线提示词 |
| --- | --- | --- | --- |
| DeepSeek | `D:\Codes\DevOpsTool\.cache\long-run-v8\deepseek-ui` | `v8-deepseek` | [复制五包提示词](prompt-deepseek.txt) |
| GLM / ZCode | `D:\Codes\DevOpsTool\.cache\long-run-v8\glm-modules` | `v8-glm` | [复制五包提示词](prompt-glm.txt) |

两个独立会话并行启动。每条线按顺序完成五包，单包提示词可用于中断恢复和定向补测。

| 包 | Agent | 轮次 | 主题 | 前置 | 任务资料 |
| --- | --- | --- | --- | --- | --- |
| V801 | DeepSeek | D561–D590 | 窗口外壳与跨 DPI 绘制 | 共同基线 | [任务单](V801.md) · [单包提示词](prompt-V801.txt) |
| V802 | GLM / ZCode | G561–G590 | API URL 定位编辑与草稿恢复 | 共同基线 | [任务单](V802.md) · [单包提示词](prompt-V802.txt) |
| V803 | DeepSeek | D591–D620 | 只读 SQL 原生走查与结果导出 | V801 | [任务单](V803.md) · [单包提示词](prompt-V803.txt) |
| V804 | GLM / ZCode | G591–G620 | SSH/SFTP 原生另存为与确认闭环 | V802 | [任务单](V804.md) · [单包提示词](prompt-V804.txt) |
| V805 | DeepSeek | D621–D650 | 自绘输入和中文 IME 宿主验证 | V803 | [任务单](V805.md) · [单包提示词](prompt-V805.txt) |
| V806 | GLM / ZCode | G621–G650 | 审计与追踪记录检索和详情可达 | V804 | [任务单](V806.md) · [单包提示词](prompt-V806.txt) |
| V807 | DeepSeek | D651–D680 | 实验性原生 UIA provider | V805 | [任务单](V807.md) · [单包提示词](prompt-V807.txt) |
| V808 | GLM / ZCode | G651–G680 | 资产编辑和连接保存原生验收 | V806 | [任务单](V808.md) · [单包提示词](prompt-V808.txt) |
| V809 | DeepSeek | D681–D710 | Windows 候选包与 SQL 发布前联审 | V807 | [任务单](V809.md) · [单包提示词](prompt-V809.txt) |
| V810 | GLM / ZCode | G681–G710 | 非 SQL 组合验收与收件对账 | V808 | [任务单](V810.md) · [单包提示词](prompt-V810.txt) |

使用 [交付与文件所有权](contract.md) 管理共享接线。主项目运行 `.\tasks\long-run-v8\status.ps1` 查看各包结果，`-RequireComplete` 核对十包完整交付。两线交齐后由 Codex 统一复核、修复、联调、双架构测试和本地合并。
