# v9 · 双 Agent 五包长任务

v8 双线合并提交为 `0defea0`，共同任务基线为 `v9-ui-baseline`。DeepSeek 与 GLM 各五包，每包 50 轮，各 250 轮。两条线并行，各自按五包顺序完成。 [v8 联审](../long-run-v8/integration-review.md) · [DevTools 参考](../long-run-v7/devtools-reference.md)

| Agent | 工作树 | 分支 | 可复制总提示词 |
| --- | --- | --- | --- |
| DeepSeek | `D:\Codes\DevOpsTool\.cache\long-run-v9\deepseek-ui` | `v9-deepseek` | [DeepSeek 五包](prompt-deepseek.txt) |
| GLM / ZCode | `D:\Codes\DevOpsTool\.cache\long-run-v9\glm-modules` | `v9-glm` | [GLM 五包](prompt-glm.txt) |

| 包 | Agent | 轮次 | 主题 | 上一包 | 任务单与提示词 |
| --- | --- | --- | --- | --- | --- |
| V901 | DeepSeek | D711–D760 | 自绘输入与真实中文 IME | 共同基线 | [逐轮任务](V901.md) · [单包提示词](prompt-V901.txt) |
| V902 | GLM / ZCode | G711–G760 | API 实际编辑与请求恢复 | 共同基线 | [逐轮任务](V902.md) · [单包提示词](prompt-V902.txt) |
| V903 | DeepSeek | D761–D810 | SQL 会话和只读执行可靠性 | V901 | [逐轮任务](V903.md) · [单包提示词](prompt-V903.txt) |
| V904 | GLM / ZCode | G761–G810 | SSH/SFTP 传输恢复与会话退出 | V902 | [逐轮任务](V904.md) · [单包提示词](prompt-V904.txt) |
| V905 | DeepSeek | D811–D860 | SQL 宽表、CSV 进度与文件完整性 | V903 | [逐轮任务](V905.md) · [单包提示词](prompt-V905.txt) |
| V906 | GLM / ZCode | G811–G860 | 审计与追踪检索及安全摘要复制 | V904 | [逐轮任务](V906.md) · [单包提示词](prompt-V906.txt) |
| V907 | DeepSeek | D861–D910 | 实验性 UIA 原生桥与客户端验证 | V905 | [逐轮任务](V907.md) · [单包提示词](prompt-V907.txt) |
| V908 | GLM / ZCode | G861–G910 | 连接资产保存、编辑与实机表单 | V906 | [逐轮任务](V908.md) · [单包提示词](prompt-V908.txt) |
| V909 | DeepSeek | D911–D960 | Windows 兼容与 SQL 候选版本 | V907 | [逐轮任务](V909.md) · [单包提示词](prompt-V909.txt) |
| V910 | GLM / ZCode | G911–G960 | 非 SQL 联调和关窗验收 | V908 | [逐轮任务](V910.md) · [单包提示词](prompt-V910.txt) |

## 收件和联调

各包按 [交付与文件所有权](contract.md) 保存 50 轮台账与十组证据。每个 Agent 收到一份总提示词即可在同一会话连续工作，单包提示词用于恢复和定向复测。在主项目运行 `.\tasks\long-run-v9\status.ps1` 查看当前状态，使用 `-RequireComplete` 检查十包齐备。两条线交齐后 Codex 统一处理共享接线、代码评审、复测和本地合并。
