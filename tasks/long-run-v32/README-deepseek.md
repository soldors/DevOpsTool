# OpsTool v32 · DeepSeek 五包开发队列

DeepSeek 连续执行 5 个大任务包，每包 50 轮，共 250 轮，编号 D3351–D3600。

产品修复提交 `2d550349` 已合入本地 `main`。本轮从联审后的 `bf4d6de4` 派发，标签 `v32-deepseek-baseline`，分支 `v32-deepseek`，工作树 `D:/Codes/DevOpsTool/.cache/long-run-v32/deepseek-ui`。原 v31 `9257f81f` 作为历史证据。

优先补齐 v31 联审发现的编辑器 HWND、实际图标缓存、失败动作命中、外部 UIA 预枚举和事件。49 项原 PARTIAL 与本次实证逐项关联。环境不足时记录对应复跑步骤。

| 包 | 轮次 | 主要交付 |
| --- | --- | --- |
| [D32-01 原生外壳、绘制与 v31 补证](D32-01.md) | D3351–D3400 | 补齐真实编辑器 HWND、主题切换图标缓存和失败动作命中这三项证据，交付顶栏、字体与跨尺寸回归。 |
| [D32-02 SQL 编辑、查找与真实 IME](D32-02.md) | D3401–D3450 | 从正常快捷键和 Scintilla 多标签入口验证选区、视口、复合字符与查找归属。用真实中文前台补足注入范围。 |
| [D32-03 SQL 结果身份、文件导出和历史](D32-03.md) | D3451–D3500 | 交付宽表导航、结果换代、原值复制、CSV 提交与历史详情的完整链路。结果服务和导出核心归 Core，界面端复用现有契约。 |
| [D32-04 实验 UIA、外部客户端与窗口资源](D32-04.md) | D3501–D3550 | 保留实验 UIA 默认关闭，用原生 MTA 客户端验证真实 RuntimeID、属性与结构事件、双实例隔离。模型测试与实机读屏各自取证。 |
| [D32-05 Win7/Win10 候选、跨屏与整线终验](D32-05.md) | D3551–D3600 | 建立包含审定修复的新四候选，记录源码、PE、SHA256、实际冒烟与各目标机缺项。沿统一产物运行 SQL、窗口、输入法和 UIA 回归。 |

[复制整线提示词](prompt-deepseek.txt) · [执行约定](contract-deepseek.md) · [v31 联审](../long-run-v31/deepseek-integration-review.md) · [机检包定义](packages.json) · [所有权](ownership.json)

```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/.cache/long-run-v32/deepseek-ui/tasks/long-run-v32/status.ps1" -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v32"
pwsh -NoProfile -File "D:/Codes/DevOpsTool/.cache/long-run-v32/deepseek-ui/tasks/long-run-v32/status.ps1" -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v32" -Package D32-01 -RequireCheckpoint
pwsh -NoProfile -File "D:/Codes/DevOpsTool/.cache/long-run-v32/deepseek-ui/tasks/long-run-v32/status.ps1" -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v32" -RequireComplete
```

`READY_WITH_GAPS` 表示台账齐全且仍有 PARTIAL 或 BLOCKED。Win7 SP1 x86 上已经确认的旧候选与本轮候选各用自己的 SHA 和验收结果。
