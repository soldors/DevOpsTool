# v6 · 双 Agent 五包长任务

代码起点是已合并的补修版 `c494e38`。两条线从同一个 `v6-ui-baseline` 开工，各 5 包、每包 30 轮，共 300 轮。已有原型、SQL 复制、审计详情和 Win7 兼容边界继续有效。 [主程序补修联审](../ui-followup-20261123/integration-review.md) · [界面规范](../../docs/ui-design-spec.md)

| 路线 | 工作树 | 分支 | 一次发送 |
| --- | --- | --- | --- |
| DeepSeek | `D:\Codes\DevOpsTool\.cache\long-run-v6\deepseek-ui` | `v6-deepseek` | [五包总提示词](prompt-deepseek.txt) |
| GLM / ZCode | `D:\Codes\DevOpsTool\.cache\long-run-v6\glm-modules` | `v6-glm` | [五包总提示词](prompt-glm.txt) |

用两个独立会话分别发送总提示词。V601 与 V602 可并行启动，同一路线按前包结束引用接续。单包提示词用于单包补跑或断点恢复。

| 包 | Agent | 轮次 | 主题 | 上一包 | 任务资料 |
| --- | --- | --- | --- | --- | --- |
| V601 | DeepSeek | D261–D290 | SQL 对象浏览和连接选择闭环 | 共同基线 | [逐轮任务](V601.md) · [单包提示词](prompt-V601.txt) |
| V602 | GLM / ZCode | G261–G290 | API 请求编辑和保存工作流 | 共同基线 | [逐轮任务](V602.md) · [单包提示词](prompt-V602.txt) |
| V603 | DeepSeek | D291–D320 | SQL 结果表浏览与宽表细节 | V601 | [逐轮任务](V603.md) · [单包提示词](prompt-V603.txt) |
| V604 | GLM / ZCode | G291–G320 | SSH 与 SFTP 会话操作闭环 | V602 | [逐轮任务](V604.md) · [单包提示词](prompt-V604.txt) |
| V605 | DeepSeek | D321–D350 | Scintilla 编辑与键盘操作完善 | V603 | [逐轮任务](V605.md) · [单包提示词](prompt-V605.txt) |
| V606 | GLM / ZCode | G321–G350 | 审计与本地 SQL 追踪记录闭环 | V604 | [逐轮任务](V606.md) · [单包提示词](prompt-V606.txt) |
| V607 | DeepSeek | D351–D380 | 原生 UI Automation 小范围验证 | V605 | [逐轮任务](V607.md) · [单包提示词](prompt-V607.txt) |
| V608 | GLM / ZCode | G351–G380 | 资产管理和连接表单可靠性 | V606 | [逐轮任务](V608.md) · [单包提示词](prompt-V608.txt) |
| V609 | DeepSeek | D381–D410 | 原生窗口兼容与交付验收 | V607 | [逐轮任务](V609.md) · [单包提示词](prompt-V609.txt) |
| V610 | GLM / ZCode | G381–G410 | 非 SQL 并发恢复与交付验收 | V608 | [逐轮任务](V610.md) · [单包提示词](prompt-V610.txt) |

提交遵守 [交付与文件所有权](contract.md)。在主项目运行 `.\tasks\long-run-v6\status.ps1` 查看十包的起止引用、轮次、交付缺口和代码边界。两线各交齐后由 Codex 复查、接线和合并。
