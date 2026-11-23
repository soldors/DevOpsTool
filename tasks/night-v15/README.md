# OpsTool night-v15 夜间任务

两条线各 3 个主任务、3 个候补。此次从已联审的 v14 产品基线派发，标签 `night-v15-follow-up-base`。上轮夜间分支在发单时均仍在 `3af770e`，两套队列独立收件。此次优先对象树、编辑器、参数表、SSH PTY 和审计列表的真实场景。 [上一轮队列](../night-v14/follow-up.md) · [v14 联合评审](../long-run-v14/integration-review.md)

| Agent | 分支 | 任务单 | 长任务提示词 |
| --- | --- | --- | --- |
| DeepSeek | `night-v15-deepseek` | [D1–D6](deepseek.md) | [复制 DeepSeek](prompt-deepseek.txt) |
| GLM / ZCode | `night-v15-glm` | [G1–G6](glm.md) | [复制 GLM](prompt-glm.txt) |

DeepSeek 负责 SQL、Scintilla 与其界面，GLM 负责 API、SSH/SFTP、审计与资产。共有状态、通用 Win32 路由、服务底层及构建脚本由 Codex 协调。新文件使用 `ui_v15_sql_`、`ui_v15_shell_`、`ui_v15_a11y_` 或 `ui_v15_modules_`，以 [机器所有权](ownership.json) 为准。界面以 [用户 HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) 和 [项目规范](../../docs/ui-design-spec.md) 为准。

## 首项与连续执行

首项各选 D1、G1。共用桌面时，DeepSeek 先取对象树前台证据，GLM 同期准备回环请求夹具；第一段实际前台完成后交 GLM。缺授权前台时，使用可用的隔离回环或候补。首项通过结构检查后推进后续任务；候补可用于环境不足或主任务提前完成。各证据写实际层级，实际缺项标 `PARTIAL`，附复测入口与所需环境。

## 收件

各项在 `reports/<线路>/night-v15/<任务ID>/` 提交 `RESULT.md` 和原始证据。文件要写明实际输入、环境、观察到的结果、命令及退出码或实测数据，按以下机器可读字段引用真实已提交的文件。

```text
Status: PARTIAL
Evidence: LOOPBACK|checks/catalog-paging.log
```

前一轮检查工具支持新队列参数。提交候补时使用实际任务 ID。结构检查验证提交归属及证据存在，实际效果以行为记录为准。

```powershell
pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1 -Queue night-v15 -Agent DeepSeek -Task D1
pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1 -Queue night-v15 -Agent GLM -Task G1
```

每线最终独立提交 `reports/<线路>/night-v15/FINAL.md`，按任务 ID 汇总检查点 SHA、实际证据、用户可见修复、共享接线建议和待实测项。Codex 收件后统一联审。
