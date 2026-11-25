# OpsTool 三线续派 · 2026-11-25

沿用三条线各 5 包 × 50 轮的现有任务书。下表统计的是派发时已提交并通过结构机检的轮次，PASS、PARTIAL 以对应证据为准。

下一批新增任务见 [v33 三线队列](../long-run-v33/README.md)。

| 线路 | 已过检查点 | 剩余任务 | 提示词 |
| --- | ---: | --- | --- |
| Core | 190/250 | C31-04 收尾 C3291–C3300，C31-05 C3301–C3350，共 60 轮 | [Core 续跑](prompt-core.txt) |
| DeepSeek | 160/250 | D32-04 D3511–D3550，D32-05 D3551–D3600，共 90 轮 | [DeepSeek 续跑](prompt-deepseek.txt) |
| GLM | 160/250 | G32-04 G3511–G3550，G32-05 G3551–G3600，共 90 轮 | [GLM 续跑](prompt-glm.txt) |

各线从执行时的最新有效检查点接力。Core 收口双版本真库和 CSV。DeepSeek 优先复现并处理编辑器 UIA Name 暴露草稿，同时完成外部回调验收。GLM 先复核审计坏行与文件占用的证据配对，再收口审计、资产和多模块关停。

DeepSeek 和 GLM 的桌面操作各自使用独占的可操作会话。共享桌面无法独占时登记 PARTIAL。涉及公共输入、共享状态或跨线代码的缺陷交 Codex 联调。

[Core 任务书](../long-run-v31/README.md) · [DeepSeek 任务书](../long-run-v32/README-deepseek.md) · [GLM 任务书](../long-run-v32/README.md)
