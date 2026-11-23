# OpsTool v14 · 两条线各八包

共同产品基线 `909615df141531c4aff19b095a154e4521fcbc9a`，派发标签 `v14-ui-baseline`。DeepSeek 和 GLM 各 8 包，每包 50 轮，总计 800 轮。两线使用独立工作树，先按本线顺序交付，再由 Codex 统一联审。 [v13 联合评审](../long-run-v13/integration-review.md)

| Agent | 工作树 | 分支 | 总提示词 |
| --- | --- | --- | --- |
| DeepSeek | `D:\Codes\DevOpsTool\.cache\long-run-v14\deepseek-ui` | `v14-deepseek` | [复制整线提示词](prompt-deepseek.txt) |
| GLM / ZCode | `D:\Codes\DevOpsTool\.cache\long-run-v14\glm-modules` | `v14-glm` | [复制整线提示词](prompt-glm.txt) |

| 包 | Agent | 轮次 | 任务 | 前置 | 入口 |
| --- | --- | --- | --- | --- | --- |
| V1401 | DeepSeek | D2111–D2160 | 独立 Windows 目标机与离线验收 | 派发基线 | [逐轮任务](V1401.md) · [单包提示词](prompt-V1401.txt) |
| V1402 | GLM / ZCode | G2111–G2160 | API 工作稿、保存与实际重开 | 派发基线 | [逐轮任务](V1402.md) · [单包提示词](prompt-V1402.txt) |
| V1403 | DeepSeek | D2161–D2210 | SQL 原生保存对话框与中文输入验收 | V1401 | [逐轮任务](V1403.md) · [单包提示词](prompt-V1403.txt) |
| V1404 | GLM / ZCode | G2161–G2210 | 受保护 API、响应归属与故障恢复 | V1402 | [逐轮任务](V1404.md) · [单包提示词](prompt-V1404.txt) |
| V1405 | DeepSeek | D2211–D2260 | 实验 UIA 外部事件与读屏 | V1403 | [逐轮任务](V1405.md) · [单包提示词](prompt-V1405.txt) |
| V1406 | GLM / ZCode | G2211–G2260 | SSH 主机信任、终端回收与重连 | V1404 | [逐轮任务](V1406.md) · [单包提示词](prompt-V1406.txt) |
| V1407 | DeepSeek | D2261–D2310 | SQL 宽表键盘选择与系统剪贴板 | V1405 | [逐轮任务](V1407.md) · [单包提示词](prompt-V1407.txt) |
| V1408 | GLM / ZCode | G2261–G2310 | SFTP 原生另存为、覆盖与断线回滚 | V1406 | [逐轮任务](V1408.md) · [单包提示词](prompt-V1408.txt) |
| V1409 | DeepSeek | D2311–D2360 | SQL 多会话、目标绑定与恢复 | V1407 | [逐轮任务](V1409.md) · [单包提示词](prompt-V1409.txt) |
| V1410 | GLM / ZCode | G2311–G2360 | 审计、SQL 追踪重开与系统摘要复制 | V1408 | [逐轮任务](V1410.md) · [单包提示词](prompt-V1410.txt) |
| V1411 | DeepSeek | D2361–D2410 | 宽表 CSV 导出、取消与文件原子性 | V1409 | [逐轮任务](V1411.md) · [单包提示词](prompt-V1411.txt) |
| V1412 | GLM / ZCode | G2361–G2410 | 连接资产、凭据迁移与保存回滚 | V1410 | [逐轮任务](V1412.md) · [单包提示词](prompt-V1412.txt) |
| V1413 | DeepSeek | D2411–D2460 | 顶栏、图标、字体与真实跨 DPI | V1411 | [逐轮任务](V1413.md) · [单包提示词](prompt-V1413.txt) |
| V1414 | GLM / ZCode | G2411–G2460 | 真实进程并发关窗与重启恢复 | V1412 | [逐轮任务](V1414.md) · [单包提示词](prompt-V1414.txt) |
| V1415 | DeepSeek | D2461–D2510 | SQL 与 Windows 候选最终交接 | V1413 | [逐轮任务](V1415.md) · [单包提示词](prompt-V1415.txt) |
| V1416 | GLM / ZCode | G2461–G2510 | 非 SQL 联调候选与完整交接 | V1414 | [逐轮任务](V1416.md) · [单包提示词](prompt-V1416.txt) |

## 开工与收件

每线复制一份总提示词即可。已知 v13 产品基线包含现行 API URL 鼠标/键盘入口、下载目标注入和窗口退出清理，需在实际入口验证，发现缺陷才修。GLM v13 的测试差异已复核，原台账未通过逐包证据检查。

每五轮提交实际证据后用 [台账生成器](write-progress-group.ps1) 追加，提交台账后执行 [检查脚本](status.ps1) 的 `-Package <包ID> -RequireCheckpoint`。独立完成的包用 `-RequireComplete`，整线用 `-Agent DeepSeek -RequireComplete` 或 `-Agent GLM -RequireComplete`。独立 Win7/Win10、真实 DPI/RDP、中文 IME、读屏、系统剪贴板和前台原生对话框按实际环境记录。 [交付约定](contract.md)

## 联审结果

原始 v14 派发已收件。后续夜间队列按交付件收件，首项过检后连续推进。 [联合评审](integration-review.md) · [后续提示词](../night-v14/follow-up.md)
