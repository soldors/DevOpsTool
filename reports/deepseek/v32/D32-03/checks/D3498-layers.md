# D3498 · 原生与注入入口层级核对
| 能力 | 注入入口（已验） | 原生前台（缺项） |
| 导出路径选择 | exportDialogTarget 注入（D3466–D3470） | 原生 IFileSaveDialog（D3471–D3475 PARTIAL） |
| 覆盖确认 | 冻结快照 + 取消语义 | 实体“是/否”与旧字节保留（D3472/D3473） |
| 对话框回焦 | focusAfterPaint=export | 实体 Enter 重开（D3474） |
| 剪贴板 | clipboardWriter 注入（D3461–D3464） | 系统 CF_UNICODETEXT 独立读回（D3465） |
结论：注入层 9 项全 PASS；原生 6 项 PARTIAL（独占前台缺失），已附逐项复跑步骤。
<!-- group10 -->
