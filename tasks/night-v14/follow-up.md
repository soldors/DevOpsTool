# v14 后续夜间长任务

两条线各 3 个主任务和 3 个候补。共同基线 `night-v14-follow-up-base` 包含 v14 联合评审。现役 v14 分支和原始收件留存。 [v14 联合评审](../long-run-v14/integration-review.md) · [文件所有权](../long-run-v14/ownership.json)

| 线路 | 分支 | 任务单 | 可复制长任务提示词 |
| --- | --- | --- | --- |
| DeepSeek | `night-v14-deepseek` | [D1–D6](follow-up-deepseek.md) | [DeepSeek](prompt-next-deepseek.txt) |
| GLM | `night-v14-glm` | [G1–G6](follow-up-glm.md) | [GLM](prompt-next-glm.txt) |

从首项正常入口取得实际证据。实际缺前台可以先交 `PARTIAL` 与环境核对记录，接着跑候补。前台共用时，DeepSeek 优先 SQL 原生保存，GLM 同时跑 API 回环，前台释放后 GLM 实测 SFTP。各队列独立前进。

## 按任务收件

在 `reports/<线路>/night-v14/<任务ID>/` 写 `RESULT.md`，附当前任务的实际证据。记录实际 OS、架构、来源、用户动作、期待、实际观察、命令和退出码或文件哈希。层级沿用 v14。结果文件包含以下两个字段，证据路径相对任务目录。此示例适用于已通过当前机实际桌面验证的任务。

```text
Status: PASS
Evidence: LOCAL|checks/save-operation.log
```

每项用独立提交保存其结果、该任务新增或更新的证据和本线修复；检查脚本核对分支基线、文件归属、结果和证据提交。机器通过表示交付结构可复查，实际环境和效果以原始证据为准。首项过检后继续执行。结束时每线交 `FINAL.md`，列实际交付、修复和剩余缺项，Codex 据此统一联审。

```powershell
pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1 -Agent DeepSeek -Task D1
pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1 -Agent GLM -Task G1
```
