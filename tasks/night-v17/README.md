# OpsTool night-v17 夜间长任务

DeepSeek 和 GLM 各 5 个主任务、5 个候补，合计 20 个交付项。两条线共享派发标签 `night-v17-follow-up-base`，分别在新工作树执行。night-v14 DeepSeek 的交接和 night-v15 对象树分页证据可用于参考，night-v16 仍是独立队列。当前从已联审代码派发。 [v14 联合评审](../long-run-v14/integration-review.md) · [night-v16 任务](../night-v16/README.md)

| Agent | 分支 | 全部任务 | 整线提示词 |
| --- | --- | --- | --- |
| DeepSeek | `night-v17-deepseek` | [D1–D10](deepseek.md) | [复制 DeepSeek](prompt-deepseek.txt) |
| GLM / ZCode | `night-v17-glm` | [G1–G10](glm.md) | [复制 GLM](prompt-glm.txt) |

本轮每项从用户路径复现入手，修复已确认缺陷或交可复核的新证据。DeepSeek 对 SQL、Scintilla 与原生窗口，GLM 对 API、SSH/SFTP、审计和资产。共享分发、应用状态、核心适配器与构建归 Codex。新增文件沿用 v17 命名前缀，机器所有权为准。 [文件所有权](ownership.json) · [指定 HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [界面规范](../../docs/ui-design-spec.md)

## 连续执行

DeepSeek 从对象树权限失败与重试开始，GLM 从 API 环境预览与门禁开始。一条线用共用前台时，另一线做回环或不依赖焦点的工作。缺授权前台或独立目标机时写实际 `PARTIAL`、补测条件和已验证范围，继续下一主项或候补。首个检查点过检后连续执行其余可做任务。

## 独立提交与报告

每项在 `reports/<线路>/night-v17/<任务ID>/` 提交 `RESULT.md` 和实际原始证据。记录输入、运行环境、复现动作、观测结果、退出码或文件校验值。以下两个字段供机器读取，证据路径必须存在于该任务提交内。

```text
Status: PARTIAL
Evidence: LOOPBACK|checks/catalog-retry.log
```

```powershell
pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1 -Queue night-v17 -Agent DeepSeek -Task D1
pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1 -Queue night-v17 -Agent GLM -Task G1
```

检查结构以后读实际证据。每线最终单独提交 `reports/<线路>/night-v17/FINAL.md`，包含所有可执行任务的结论、修复与实测证据、源码起止 SHA、共享入口建议和剩余实机缺项。
