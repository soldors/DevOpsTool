# DeepSeek · v5 原型精简 进度（PROGRESS）

- 工作树：`D:\Codes\DevOpsTool\.cache\long-run-v5\deepseek-ui`，分支 `v5-deepseek-ui`
- 任务基线：`v5-ui-baseline` = `276f5fe8f7667bbc2168fe43961996f193c0a2ee`；`263a27a`（Smooth GDI fonts and shared icons）为其祖先（`git merge-base --is-ancestor 263a27a HEAD` 退出 0）。`276f5fe` 仅新增 v5 任务文档，`cmd/`、`internal/` 代码与 `263a27a` 完全一致。
- 环境：Windows 10.0.26300（Win11 内核）AMD64，Go 1.26.1；本机 150%（144 DPI），屏幕 1707×1067 物理。
- 只改契约中 DeepSeek 所有的文件 + `reports/deepseek/v5/`。

## 基线抓取（263a27a / GDI Demo，96 DPI 模拟）

- `shots/base-sql-light.png`（1440×900）、`base-sql-compact.png`（1000×720）、`base-sql-dark.png`（1440×900）
- 基线 `go build ./...` 0、`go vet ./...` 0、`go test ./...` 全 ok、GDI/D2D 冒烟 PASS、paintprobe/keyboardprobe PASS。
- 基线问题（对照 HTML）：顶栏长标签；SQL 有三块重复标题（大标题「订单状态核验」+「执行目标」抬头+「SQL 编辑器」标题）；工具栏含「格式化/更多」模拟入口；结果区统计「126 条记录·48ms」与说明重复；底栏含 `GDI 预览`、重复 `UTF-8`、硬编码 API 环境/SSH 主机名。

## 逐项工作与状态

| 步骤 | 状态 | 改动 |
| --- | --- | --- |
| 1a 顶栏短导航 | 通过 | `paint_shell_windows.go`：导航标签恒为短标签「SQL/API/SSH/追踪/审计/资产」；`moduleNavWidth` 收窄（78/74/74/78/78/74）。保留品牌、主题、设置、窗口按钮。 |
| 1b 底栏精简 | 通过 | `paintStatusBar` 重写：仅显示有来源的当前状态（SQL 连接名 + 任务状态 + 错误 statusMsg）；移除 `GDI 预览`、重复 `UTF-8`、硬编码 API 环境/SSH 主机名；绑定用文字表达不画“在线”。 |
| 1c 原生手势 | 通过（基线保留） | 标题栏拖动、双击最大化/还原、最小化、默认居中沿用 baseline（chrome/native 未改动）；`WM_NCLBUTTONDBLCLK`/`hitCaption`/`SW_RESTORE` 均在位。 |
| 2 SQL 结构 | 通过 | 合并大标题/执行目标抬头/编辑器标题为：会话标签 + db-chip（环境·连接）+ 执行按钮（会话条）；矮工具行（停止/连接/光标）；编辑器无重复标题；结果上下排列。`layout_windows.go` 移除独立 targetBar，`sqlToolStripHeight=32`。 |
| 2b 生产/只读相邻 | 通过 | db-chip 生产为琥珀色文字+点；执行目标与执行相邻；紧凑窗保留运行(执行)/停止/换连接。 |
| 3 删除模拟入口 | 通过 | 删除「格式化/更多」绘制与命中；`interaction_windows.go` 移除 `format` 动作。结果区：`N 行 · ms` 摘要合并到结果面板头（tab 行右侧），移除独立统计行重复；保留消息/历史/筛选/分页/CSV/原值复制/详情。未加事务/片段/执行计划/耗时图。 |
| 4 所有权与 DPI | 通过 | 未改 GLM 文件；保留 `layout.workArea`、`paintModule`、`paintHistoryTable`、共享按钮/徽标；**保留共享常量 `toolbarHeight=48`**（不改，避免破坏 GLM v4 锚点测试），SQL 专用 `sqlToolStripHeight=32`。单次 DPI 换算不变。 |

## 验证（本轮）

- `go build ./...` 0；`go vet ./...` 0；`go test ./...` 全 ok（含 GLM `TestG81TableRowAndToolbarAnchors` 仍通过，因未改 `toolbarHeight`）。
- GDI 冒烟 PASS、D2D 冒烟 PASS、`-paintprobe` PASS（空白悬停 0 重绘、GDI 句柄无增长）、`-keyboardprobe` PASS（6 模块焦点链、0 空标签，证实 格式化/更多 已撤下焦点）。
- 截图：`after-sql-light.png`、`after-sql-compact.png`、`after-sql-dark.png`、`after-sql-dpi120.png`、`after-sql-dpi144.png`。

## 检查点 / 待实机

- 本地提交（见最终提交）。
- 待实机：真实 100%/125% 系统 DPI、RDP、Win7/Win10 独立实机、中文 IME 组合；DPI 120/144 为 `-forcedpi` 模拟；本机窗口因屏幕上限，120/144 样本实际客户区录于 FINAL。
- 跨线：本次未改动任何共享常量语义（`toolbarHeight` 保持 48）；SQL 使用自有 `sqlToolStripHeight`，无需 GLM 配合；API/SSH/追踪/审计/资产的页面仍由其绘制文件负责，本线未触碰。
