# v10 · 双 Agent 五包长任务

v9 主程序集成以 `0d3570fb6fd6a4a4df8e01ea3e6c9f55bf99b0a9` 为代码基线。`v10-ui-baseline` 在该提交上增加本轮派发文件。DeepSeek 与 GLM 各五包，每包 50 轮，共 500 轮。两条线并行，各自按包顺序推进。 [v9 联审](../long-run-v9/integration-review.md) · [DevTools 实现参考](../long-run-v7/devtools-reference.md)

| Agent | 工作树 | 分支 | 按整线一次复制 |
| --- | --- | --- | --- |
| DeepSeek | `D:\Codes\DevOpsTool\.cache\long-run-v10\deepseek-ui` | `v10-deepseek` | [DeepSeek 总提示词](prompt-deepseek.txt) |
| GLM / ZCode | `D:\Codes\DevOpsTool\.cache\long-run-v10\glm-modules` | `v10-glm` | [GLM / ZCode 总提示词](prompt-glm.txt) |

| 包 | Agent | 轮次 | 主题 | 上一包 | 任务单和提示词 |
| --- | --- | --- | --- | --- | --- |
| V1001 | DeepSeek | D961–D1010 | 窗口壳层、DPI 与原型校准 | 共同基线 | [逐轮任务](V1001.md) · [单包提示词](prompt-V1001.txt) |
| V1002 | GLM / ZCode | G961–G1010 | API 请求真实编辑、发送和恢复 | 共同基线 | [逐轮任务](V1002.md) · [单包提示词](prompt-V1002.txt) |
| V1003 | DeepSeek | D1011–D1060 | SQL 运行会话、宽表和 CSV 前台闭环 | V1001 | [逐轮任务](V1003.md) · [单包提示词](prompt-V1003.txt) |
| V1004 | GLM / ZCode | G1011–G1060 | SSH/SFTP 会话、原生另存为与退出 | V1002 | [逐轮任务](V1004.md) · [单包提示词](prompt-V1004.txt) |
| V1005 | DeepSeek | D1061–D1110 | 真实中文 IME、SQL 查找和 Scintilla 焦点 | V1003 | [逐轮任务](V1005.md) · [单包提示词](prompt-V1005.txt) |
| V1006 | GLM / ZCode | G1061–G1110 | 审计与追踪检索、详情及系统剪贴板 | V1004 | [逐轮任务](V1006.md) · [单包提示词](prompt-V1006.txt) |
| V1007 | DeepSeek | D1111–D1160 | 实验 UIA 原生 provider 与真实客户端 | V1005 | [逐轮任务](V1007.md) · [单包提示词](prompt-V1007.txt) |
| V1008 | GLM / ZCode | G1111–G1160 | 连接资产、原生表单、测试与重开 | V1006 | [逐轮任务](V1008.md) · [单包提示词](prompt-V1008.txt) |
| V1009 | DeepSeek | D1161–D1210 | Windows 候选包和 DeepSeek 桌面矩阵终验 | V1007 | [逐轮任务](V1009.md) · [单包提示词](prompt-V1009.txt) |
| V1010 | GLM / ZCode | G1161–G1210 | 非 SQL 联合联调、关窗恢复与交付 | V1008 | [逐轮任务](V1010.md) · [单包提示词](prompt-V1010.txt) |

## 运行与收件

- 用户把两份总提示词分别复制给对应 Agent。每份总提示词已指定完整五包。同一条线中断后按该线最新 end 标签和已保存台账续跑。单包提示词用于定向复测。
- 两线只在授权桌面时段操作原生前台。没有目标机或窗口前台时，完成可独立的协议和注入路径，并把对应实机轮次标为 PARTIAL。
- 在主项目运行 `pwsh -NoProfile -File .\tasks\long-run-v10\status.ps1` 查看当前十包。用 `-Package V1001 -RequireComplete` 检查一个已封包的任务，用 `-RequireComplete` 收件全部十包。
- 收件通过代表台账及提交结构齐备。实测分级和真实待验项由 Codex 在两条线交齐后统一复核、联调和本地合并。 [交付与所有权](contract.md)
