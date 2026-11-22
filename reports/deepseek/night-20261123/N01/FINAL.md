# N01 · v5 交付差异修整与顶栏验收 · FINAL（D111–D140）

## 摘要

- 工作树：`D:\Codes\DevOpsTool\.cache\night-20261123\deepseek-ui`，分支 `night-20261123-deepseek`
- 包起始：`night-20261123-N01-start` = `bcc994c`（= `night-20261123-deepseek-base`，含 9a84d7e 源码 + d92fa53 报告）
- 结论：30 轮全部执行，PASS 30 / PARTIAL 0 / BLOCKED 0。交付版 v5 结构经真实截图、探针与测试复核稳健；未复现阻断性裁切/命中/状态缺陷，仅登记顶栏 46 与原值入口两项偏差供 Codex 裁决。
- v5 快照采收：DeepSeek 基线已预置 d92fa53 的 18 个本方源文件与报告（0 未提交），N01 直接采用，无需 apply patch；跨线共享文件（interaction/font/ime/main/paint_probe/API-SSH 接线）未改，交 Codex。

## 30 轮结果（PASS）

| 轮次 | 要点 | 证据 |
| --- | --- | --- |
| D111 | 隔离分支含 9a84d7e 源码 / d92fa53 报告；build/vet/test 全绿 | PROGRESS.csv |
| D112 | 偏差台账：顶栏 46（参考 52，沿用 v4 裁决）、结果原值经详情、待实机项 | 本文件 §偏差 |
| D113 | 改前样本：SQL 浅/紧凑/深 + API + SSH，客户区实录 @96 | `shots/D113-*.png` |
| D114 | 顶栏 46 内品牌/导航/主题/窗口按钮测量与命中 | `shots/D113-sql-light.png` |
| D115 | 窄窗 900×640 必要入口全部可见可点 | `shots/D115-narrow-900.png` |
| D116 | 短标签与可读名称（导航 act label=m.label()） | `D136-keyboardprobe.log` blank=0 |
| D117 | 拖动/命中：caption=2 + topBarControls 分离 | `D136-keyboardprobe.log` |
| D118 | 主题切换状态/图标（浅深对齐） | `shots/D130-sql-dark-1440.png` |
| D119 | 底栏长连接名+状态+错误顺序布局 | `shots/D113-sql-light.png` 底栏 |
| D120 | 底栏 8 状态矩阵可复跑校验 | `TestNightStatusBarTaskMatrix` PASS |
| D121 | 对象树选中/绑定/生产组层次 | `shots/D122-tree-1000.png` |
| D122 | 深层对象缩进/省略/展开命中 | `shots/D122-tree-1000.png` |
| D123 | 浅色分隔线/卡片边缘（SoftBorder） | `shots/D113-sql-light.png` |
| D124 | 多/长标签溢出守卫、关闭+新增热区 | `shots/D113-sql-light.png` |
| D125 | 目标 chip 生产/测试/只读/未绑定三态 | `shots/D113-sql-light.png` |
| D126 | 近最小宽占位优先级 | `shots/D126-narrow-1024.png`,`D115-narrow-900.png` |
| D127 | 运行/取消按钮宽随文案、命中更新 | 代码 paintSessionBar 文案分支 |
| D128 | 工具条光标信息窄布局右对齐 | `shots/D115-narrow-900.png` |
| D129 | 编辑器/分栏上下边缘约束 | layoutSQL |
| D130 | 同逻辑尺寸常规/窄/深新证据 | `D113-sql-light`,`D126-narrow-1024`,`D130-sql-dark-1440` |
| D131 | 结果头计数/耗时/导出相互位置 | `shots/D113-sql-light.png` |
| D132 | 筛选字段焦点/省略/布局 | `shots/D113-sql-light.png` |
| D133 | 行详情复制原值经详情/抽屉（v5 语义） | `shots/D133-inspector.png` |
| D134 | 结果/消息/历史切换空白与焦点一致 | paintResults |
| D135 | 新旧锚点归档（见 §锚点） | `shots/D113-sql-light.png` |
| D136 | SQL 工具行 32 与共享 48 隔离 | `TestG81TableRowAndToolbarAnchors` PASS |
| D137 | DPI 120/144 模拟（实际 1500×950/1500×1000） | `shots/D137-sql-dpi120|144.png` |
| D138 | GDI 冒烟/键盘/重绘探针 | `D136-keyboardprobe.log`,`D138-paintprobe.log`,`D138-gdi-smoke.log` |
| D139 | 仅提交所需差异与证据 | `git diff` 范围核对 |
| D140 | 结项三报告 + N01-end | 本文件 |

## 锚点（96 DPI 逻辑，客户区 1440×900，Win11 内核 AMD64，Demo 126 行）

| 锚点 | 目标 | 实测 |
| --- | --- | --- |
| 顶栏高 | 46（沿用 v4；参考 52） | 46 |
| 会话条高 | 40 | 40 |
| SQL 矮工具行 | 32 | 32 |
| 侧栏宽 常规/紧凑 | 268 / 208 | 268 / 208 |
| 状态栏高 | 28 | 28 |
| 结果行高 | 34 | 34 |
| 详情抽屉 | 320 | 320 |
| 圆角 控件/面板 | 6 / 8 | 6 / 8 |

## 测试命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` | 0 | 通过 |
| `go vet ./...` | 0 | 通过 |
| `go test ./...` | 0 | 全 ok（含 `TestNightStatusBarTaskMatrix`、`TestG81TableRowAndToolbarAnchors`） |
| `go run ./cmd/opstool -smoke -render gdi` | 0 | PASS |
| `go run ./cmd/opstool -render gdi -paintprobe` | 0 | PASS（空白 0 重绘，句柄 104→103） |
| `go run ./cmd/opstool -render gdi -keyboardprobe` | 0 | PASS（6 模块，SQL 23 焦点区，0 空标签） |

## 偏差 / 待实机 / 待裁决

- **顶栏 46 vs 参考 52**：沿用 v4 用户要求，登记供 Codex 裁决。
- **结果原值复制**：经行详情/抽屉（v5 语义），如需单列按钮由 Codex 裁决。
- 待实机：真实 100%/125% 系统 DPI、RDP、跨屏、Win7/Win10 独立实机、中文 IME、屏幕阅读器；DPI 120/144 为 `-forcedpi` 模拟且受屏幕上限裁切（实录 1500×950/1500×1000）。
