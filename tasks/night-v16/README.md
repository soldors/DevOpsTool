# OpsTool night-v16 夜间任务

两线各 3 个主任务和 3 个候补，派发标签 `night-v16-follow-up-base`。本轮从已有联审基线独立派发，night-v14 有在途工作，night-v15 保留独立队列。 [上一轮任务](../night-v15/README.md) · [v14 联合评审](../long-run-v14/integration-review.md)

| Agent | 分支 | 任务单 | 总提示词 |
| --- | --- | --- | --- |
| DeepSeek | `night-v16-deepseek` | [D1–D6](deepseek.md) | [复制 DeepSeek](prompt-deepseek.txt) |
| GLM / ZCode | `night-v16-glm` | [G1–G6](glm.md) | [复制 GLM](prompt-glm.txt) |

DeepSeek 处理 SQL 工作台、原生外壳和实验 UIA，GLM 处理 API、SSH/SFTP、审计与资产。共用分发、共享状态、核心服务和构建交 Codex。新增本线文件使用 `ui_v16_sql_`、`ui_v16_shell_`、`ui_v16_a11y_` 或 `ui_v16_modules_`。 [文件所有权](ownership.json) · [指定 HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [界面规范](../../docs/ui-design-spec.md)

## 顺序

首项 D1 解决 SQL 历史仍走模拟提示的问题，G1 验证实际认证弹窗出入与失败恢复。若共享入口待接或前台缺失，记录可交的本线结果，使用 `PARTIAL` 并进入候补。若共用一个已授权桌面，从事回环的一线先用隔离夹具，可用前台的操作轮流验证。首个有效检查点通过后连续推进，主任务和可执行候补完成或剩余全缺环境时收尾。

## 收件

每项独立提交 `reports/<线路>/night-v16/<ID>/RESULT.md` 与实际证据。报告写明真实输入、观察、命令和退出码。下面演示状态和证据路径格式，实际填写时引用该提交中的真实文件。

```text
Status: PARTIAL
Evidence: INJECT|checks/history-detail.log
```

```powershell
pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1 -Queue night-v16 -Agent DeepSeek -Task D1
pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1 -Queue night-v16 -Agent GLM -Task G1
```

用实际任务 ID 检查结构。每线最终单独提交 `reports/<线路>/night-v16/FINAL.md`，包括各任务检查点、修复、实测证据、所缺环境和共享入口建议，由 Codex 联审。
