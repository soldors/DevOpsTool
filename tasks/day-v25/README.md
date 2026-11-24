# OpsTool day-v25 · 双线开发

产品起点 `09b5c08`。两线共用派发标签 `day-v25-follow-up-base`，分别在独立分支完成 5 个主任务和 5 个候补。 [DeepSeek day-v24 联审](../day-v24/deepseek-review.md) · [GLM day-v22 联审](../day-v22/glm-review.md)

| Agent | 工作树 | 分支 | 任务与提示词 |
| --- | --- | --- | --- |
| DeepSeek | `D:/Codes/DevOpsTool/.cache/day-v25/deepseek-ui` | `day-v25-deepseek` | [任务书](deepseek.md) · [提示词](prompt-deepseek.txt) |
| GLM | `D:/Codes/DevOpsTool/.cache/day-v25/glm-modules` | `day-v25-glm` | [任务书](glm.md) · [提示词](prompt-glm.txt) |

- [文件所有权](ownership.json)限定两个分支的改动。DeepSeek 负责 SQL 视图、Scintilla、窗口和 UIA。GLM 负责 API、SSH/SFTP、审计和资产。GLM 对共享交互文件的改动限 SSH/SFTP 键盘入口。其他跨线改动提交给 Codex 联调。
- 可复现的产品缺陷交付修复及正常入口回归。每项独立提交 `RESULT.md` 和本项新证据。缺前台或目标机时保留已验证路径、未完成步骤和复跑命令，继续执行其余任务。
- 使用 `SOURCE`、`BUILD`、`INJECT`、`LOOPBACK`、`SIM_DPI`、`LOCAL`、`TARGET` 标注证据层级。在使用真实桌面前确认测试窗口归属，前台测试按独占窗口安排分别进行。
- 收尾运行全量测试、静态检查、双架构构建与定向回归，独立提交 `FINAL.md` 并列出任务状态、检查点、产品改动、共享联调点及实机补测清单。

```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/night-v14/check-follow-up.ps1" -Queue day-v25 -Agent DeepSeek -Task D1
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/night-v14/check-follow-up.ps1" -Queue day-v25 -Agent GLM -Task G1
```

[界面规范](../../docs/ui-design-spec.md) · [HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [DevTools 参考索引](../long-run-v7/devtools-reference.md)

[DeepSeek day-v25 联审](deepseek-review.md) · [GLM day-v25 联审](glm-review.md)
