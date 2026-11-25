# OpsTool night-v30 · 三线两轮夜间开发

产品基线 `f210da4`，派发标签 `night-v30-follow-up-base`。每个 Agent 两轮合计 **30 个主任务、30 个候补**，三线合计 180 项。第二轮在同一条分支上承接第一轮的实际检查点。

| 线路 | 分支 | 独立工作树 | 任务书与提示词 |
| --- | --- | --- | --- |
| Core | `night-v30-core` | `.cache/night-v30/core` | [C1–C60](core.md) · [提示词](prompt-core.txt) |
| GLM | `night-v30-glm` | `.cache/night-v30/glm-modules` | [G1–G60](glm.md) · [提示词](prompt-glm.txt) |
| DeepSeek | `night-v30-deepseek` | `.cache/night-v30/deepseek-ui` | [D1–D60](deepseek.md) · [提示词](prompt-deepseek.txt) |

| 轮次 | 每线主任务 | 每线候补 | 接力条件 |
| --- | --- | --- | --- |
| 第一轮 | 01–15 | 31–45 | 从派发标签开工。主任务遇到环境、跨线或授权缺口时先做独立项。 |
| 第二轮 | 16–30 | 46–60 | 第一轮已完成的任务逐项提交且通过收件。记录第一轮实际 HEAD 和开放项，直接从同一分支继续。午夜或会话切换沿用已提交检查点。 |

[执行约定](contract.md) · [文件所有权](ownership.json) · [明早联审入口](morning-review.md)

[GLM G58–G60 补交记录](prompt-glm-closeout.txt)用于追溯原派发。[GLM 联审补证提示词](prompt-glm-review-fixes.txt)从 `6e0bc67` 接续，处理候选来源、关停证据与总账。G46–G51 依实际环境验收。

夜间静默工作。所有进度、决策、缺项以及需要 Codex 判断的内容写入分支报告，白天未合并的 day-v28／day-v29 队列保留各自工作树。
