# OpsTool day-v18 白天长任务

night-v17 双线收件、联审合并和复测完成。白天队列由 `day-v18-follow-up-base` 派发，基于源码合并提交 `66dc514`。两线各 5 个主任务、5 个候补。 [四夜联审](../night-v17/integration-review.md)

| 线路 | 独立工作树 | 任务单 | 提示词 |
| --- | --- | --- | --- |
| DeepSeek | `D:\Codes\DevOpsTool\.cache\day-v18\deepseek-ui` | [D1–D10](deepseek.md) | [复制 DeepSeek](prompt-deepseek.txt) |
| GLM / ZCode | `D:\Codes\DevOpsTool\.cache\day-v18\glm-modules` | [G1–G10](glm.md) | [复制 GLM](prompt-glm.txt) |

首项优先 SQL 与 SFTP 的原生另存为。共用授权桌面时 DeepSeek 先做 SQL，GLM 同时准备回环，释放前台后 GLM 实测。缺目标环境时记录实际范围和补测步骤，转入候补。首项结构检查通过后连续执行。

每项在 `reports/<线路>/day-v18/<ID>/RESULT.md` 独立归档，写 `Status: PASS`、`Status: PARTIAL` 或 `Status: BLOCKED`，并以 `Evidence: LOCAL|checks/实际日志.log` 等字段引用在该提交中新增或更新的实际文件。每线独立提交 `FINAL.md`，汇总真实路径、修复、证据和缺项。 [机器所有权](ownership.json) · [指定 HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [DevTools 源码对照](../long-run-v7/devtools-reference.md)

## 联审结果

已合入两线受审改动并生成新的本地候选。 [day-v18 联审](integration-review.md)
