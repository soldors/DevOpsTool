# OpsTool 夜间任务 · 2026-11-23

DeepSeek 与 GLM / ZCode 各有 5 个任务包，每包 30 轮，每条线 150 轮，合计 300 轮。DeepSeek 负责公共外壳、SQL 和原生兼容，GLM 负责其他五个模块。两条线并行，同一条线顺序执行。

在两个 Agent 各开一个新的执行会话，分别发送 [DeepSeek 五包总提示词](prompt-deepseek.txt) 与 [GLM 五包总提示词](prompt-glm.txt)，每条路线发送一次即可。当前执行状态由本轮 Git 起止引用和进度表决定，历史 v4/v5 goal 和结项报告作为验收背景。

| 包 | Agent | 轮次 | 主题 | 上一包 | 派发 |
| --- | --- | --- | --- | --- | --- |
| N01 | DeepSeek | D111–D140 | v5 交付差异修整与顶栏验收 | 本线基线 | [提示词](prompt-N01.txt) · [30 轮](N01.md) |
| N02 | GLM / ZCode | G111–G140 | v5 五页交接收口与交互差异修整 | 本线基线 | [提示词](prompt-N02.txt) · [30 轮](N02.md) |
| N03 | DeepSeek | D141–D170 | SQL 完整操作与宽表回归 | N01 | [提示词](prompt-N03.txt) · [30 轮](N03.md) |
| N04 | GLM / ZCode | G141–G170 | 非 SQL 模块交互回归 | N02 | [提示词](prompt-N04.txt) · [30 轮](N04.md) |
| N05 | DeepSeek | D171–D200 | 原生窗口、DPI 与重绘兼容 | N03 | [提示词](prompt-N05.txt) · [30 轮](N05.md) |
| N06 | GLM / ZCode | G171–G200 | 非 SQL 键盘与表单可达性 | N04 | [提示词](prompt-N06.txt) · [30 轮](N06.md) |
| N07 | DeepSeek | D201–D230 | Shell 和 SQL 键盘、IME 与辅助使用 | N05 | [提示词](prompt-N07.txt) · [30 轮](N07.md) |
| N08 | GLM / ZCode | G201–G230 | 非 SQL 异常状态与恢复 | N06 | [提示词](prompt-N08.txt) · [30 轮](N08.md) |
| N09 | DeepSeek | D231–D260 | SQL 与公共外壳交付前验收 | N07 | [提示词](prompt-N09.txt) · [30 轮](N09.md) |
| N10 | GLM / ZCode | G231–G260 | 非 SQL 五页交付前验收 | N08 | [提示词](prompt-N10.txt) · [30 轮](N10.md) |

在各自夜间目录只开一个写入会话。单包提示词用于按包补跑或断点恢复。N01 和 N02 先开工，同线路以交付点继续。

| 路线 | 夜间目录 | 分支 |
| --- | --- | --- |
| DeepSeek | `D:\Codes\DevOpsTool\.cache\night-20261123\deepseek-ui` | `night-20261123-deepseek` |
| GLM | `D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui` | `night-20261123-glm` |

两条工作树从共同资料提交和各自的代码基线开工。`night-20261123-deepseek-base` 包含已交付的 `9a84d7e` 源码和 `d92fa53` 的报告内容。`night-20261123-glm-base` 包含截至 `a0483fb` 的 GLM 自有模块源码、回归和进度。旧 v5 未接入差异可在 `D:\Codes\DevOpsTool\.cache\night-20261123\v5-handoff\README.md` 对照。

[交付与审查契约](contract.md) 定义每 5 轮提交、轮次证据、起止引用和跨线差异的复核办法。[机器可读任务表](packages.csv) 枚举十包。Codex 在主项目运行下面的只读命令，可查看两线分支和脏文件、缺失轮次、异常 SHA，以及哪些包具备评审证据。

```powershell
.\tasks\night-20261123\status.ps1
```

截图脚本会使用桌面前台窗口。两边自动化测试可同时执行，桌面截图与前台鼠标探针在本机错开执行。

收件、集成验证、后续裁决与实机验收见 [夜间联审](integration-review.md)。
