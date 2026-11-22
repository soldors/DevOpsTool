# OpsTool 夜间任务 · 2026-11-23

本次共五个任务包，每包 30 轮，共 150 轮。DeepSeek 负责公共外壳、SQL 和原生兼容，GLM / ZCode 负责其他五个模块。两条线并行，同一条线依次执行。

| 包 | Agent | 轮次 | 主题 | 上一包 | 派发 |
| --- | --- | --- | --- | --- | --- |
| N01 | DeepSeek | D111–D140 | v5 顶栏和 SQL 原型首屏还原 | 夜间基线 | [提示词](prompt-N01.txt) · [30 轮](N01.md) |
| N02 | GLM / ZCode | G111–G140 | v5 非 SQL 五页精简与还原 | 夜间基线 | [提示词](prompt-N02.txt) · [30 轮](N02.md) |
| N03 | DeepSeek | D141–D170 | SQL 完整操作与宽表回归 | N01 | [提示词](prompt-N03.txt) · [30 轮](N03.md) |
| N04 | GLM / ZCode | G141–G170 | API、SSH/SFTP、历史和资产交互回归 | N02 | [提示词](prompt-N04.txt) · [30 轮](N04.md) |
| N05 | DeepSeek | D171–D200 | 窗口、DPI、字体图标和重绘兼容 | N03 | [提示词](prompt-N05.txt) · [30 轮](N05.md) |

在各自夜间目录只开一个写入会话。可以把同一 Agent 的提示词按顺序一次性发给同一个会话，让它按前包交付点继续。N01 和 N02 先开工，两条线互不等待。

| 路线 | 夜间目录 | 分支 |
| --- | --- | --- |
| DeepSeek | `D:\Codes\DevOpsTool\.cache\night-20261123\deepseek-ui` | `night-20261123-deepseek` |
| GLM | `D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui` | `night-20261123-glm` |

两条工作树基于 `night-20261123-base`，祖先 `276f5fe` 是 v5 任务基线。旧 v5 两条线仍有未提交的内容。当前跟踪文件差异和未跟踪路径清单存于 `D:\Codes\DevOpsTool\.cache\night-20261123\v5-handoff\`。首包只采纳本方所有的可验证改动，旧 v5 工作树继续保留供复查。

[交付与审查契约](contract.md) 定义每 5 轮提交、轮次证据、起止引用和跨线差异的复核办法。[机器可读任务表](packages.csv) 枚举五包。Codex 在主项目运行下面的只读命令，可查看两线分支和脏文件、缺失轮次、异常 SHA，以及哪些包具备评审证据。

```powershell
.\tasks\night-20261123\status.ps1
```

截图脚本会使用桌面前台窗口。两边自动化测试可同时执行，桌面截图与前台鼠标探针在本机错开执行。
