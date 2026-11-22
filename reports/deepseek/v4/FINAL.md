# DeepSeek · D81–D110 最终报告（FINAL）

## 1. 工作树、基线与状态

- 工作树：`D:\Codes\DevOpsTool\.cache\long-run-v4\deepseek-ui`（分支 `v4-deepseek-ui`）
- 任务基线 SHA：`24d1caf1e64060e96f5f9cab2bfbccca0dd08ac7`（`v4-ui-baseline`；`4c6dd4f` 为祖先）
- 最终代码 SHA：`258f3d11bc3cccdbe6f2acc01ab4f1cfeaa491da`（D81–D110 收尾提交；本报告随后的小改动不改变源码行为）
- 完成汇总：30 轮。通过：D81–D110（其中 D107 真实多 DPI、Win7/10/11 独立、RDP、IME 为**待实机**；其余为模拟/本机实测）。

## 2. 30 轮结果

| 轮次 | 状态 | 可重跑命令 / 证据 |
| --- | --- | --- |
| D81 | 通过 | `go run ./cmd/opstool -render gdi -module sql -theme light -size 1440x900 -forcedpi 96`；`v4/shots/D81-base-sql-1440.png` / `-dark` / `-1000` |
| D82 | 通过 | SoftBorder 令牌；`v4/shots/D82-layer-sql-1440.png` |
| D83 | 通过 | `OPS_DEBUG_FONTS=1` 三档输出（UI=YaHei UI / 品牌=Segoe UI / 等宽=Consolas） |
| D84 | 通过 | `go test -run TestD48IconScaling`；`icons_windows.go` |
| D85 | 通过 | 窗口按钮 43、下划线内缩；`v4/shots/D85-shell-sql-1440.png` |
| D86 | 通过 | `-keyboardprobe`（find/settings 焦点） |
| D87 | 通过 | 状态栏截图（底部左右分区） |
| D88 | 通过 | `drawSecondaryButton`/`drawSelect` 焦点环 |
| D89 | 通过 | 生产/只读/测试徽标（截图） |
| D90 | 通过 | 侧栏 244/208（`sidebarDefault/Compact`） |
| D91 | 通过 | 侧栏活动 3px accent 条（`D82-layer` 截图可见） |
| D92 | 通过 | 浏览选中 vs 已绑定（截图 orders-prod） |
| D93 | 通过 | 会话标签（截图） |
| D94 | 通过 | 目标条 64 双行（截图 title+执行目标两行） |
| D95 | 通过 | 工具栏运行/停止/更多（`D96-sql-compact-1000`） |
| D96 | 通过 | `-size 1000x720 -forcedpi 96`；`v4/shots/D96-sql-compact-1000.png` |
| D97 | 通过 | `go test -run TestD24ContrastLightLineNumber`；编辑器截图 |
| D98 | 通过 | `go test -run TestD23SplitterClamp` |
| D99 | 通过 | 结果页标签/摘要/筛选/导出（截图） |
| D100 | 通过 | 排序图标独立（`iconSort`）；`go test -run TestD26` |
| D101 | 通过 | NULL 区分、等宽右对齐（截图/`TestD26`） |
| D102 | 通过 | `-bigresult` + `TestD26BigResultFilterSortExportOrder` |
| D103 | 通过 | 状态分支（`paintMessages`/`paintGrid`） |
| D104 | 通过 | `-inspector`；`v4/shots/D104-sql-inspector.png` |
| D105 | 通过 | `go run ./cmd/opstool -keyboardprobe` PASS |
| D106 | 通过 | `-theme dark`；`v4/shots/D106-sql-dark-1440.png` |
| D107 | 通过（模拟 DPI） | `v4/shots/D107-sql-dpi96/120/144.png`（`-forcedpi`，非真实系统缩放） |
| D108 | 通过 | `go run ./cmd/opstool -paintprobe` PASS |
| D109 | 通过 | `v4/shots/D109-api-light.png`、`D109-ssh-light.png`（复用公共外壳） |
| D110 | 通过 | 全量回归 + x64/x86 + 冒烟（见第 5 节） |

## 3. 常规 / 紧凑 / 深色 / DPI 样本与锚点

样本条件：`-render gdi`，`-forcedpi 96`（或标注），窗口 `-size`，截图 `-Full`（屏幕 1707×1067 物理截取）。

| 场景 | 设计图 | 原生改前（基线） | 原生改后（本轮） | 命令 |
| --- | --- | --- | --- | --- |
| 常规浅色 SQL | OpsTool 原型 + OpsMaster 参考 | `v4/shots/D81-base-sql-1440.png` | `v4/shots/D85-shell-sql-1440.png` | `-module sql -size 1440x900 -forcedpi 96` |
| 紧凑 SQL | 同上 | `v4/shots/D81-base-sql-1000.png` | `v4/shots/D96-sql-compact-1000.png` | `-module sql -size 1000x720 -forcedpi 96` |
| 深色 SQL | 同上 | `v4/shots/D81-base-sql-dark.png` | `v4/shots/D106-sql-dark-1440.png` | `-theme dark -module sql -size 1440x900 -forcedpi 96` |
| DPI 96/120/144 | — | — | `D107-sql-dpi96/120/144.png` | `-forcedpi 96/120/144` |

标注（常规浅色，96 DPI，逻辑=物理 1:1，客户区 1440×900；系统 Win11 内核/AMD64；数据状态=Demo orders 126 行；命令见上；提交号见末尾）：

| 锚点（逻辑像素） | 目标值 | 实测值（本轮） | 容差 |
| --- | --- | --- | --- |
| 顶栏高 | 52 | 52 | ±2 ✔ |
| 会话标签栏高 | 40 | 40 | ±2 ✔ |
| 目标条高 | 64（标题 20/26 + 4 + 目标 12/18 + 上下 8） | 64 | ±2 ✔ |
| 工具栏高 | 48 | 48 | ±2 ✔ |
| 侧栏宽（常规/紧凑） | 244 / 208 | 244 / 208 | ±2 ✔ |
| 状态栏高 | 28 | 28 | ±2 ✔ |
| 结果表行高 | 34 | 34 | ±2 ✔ |
| 详情抽屉宽 | 320 | 320 | ±2 ✔ |
| 主按钮高 | 32 | 32 | ±2 ✔ |

> 说明：DPI 为 `-forcedpi` 模拟渲染（本机 150%），按 `px=round(逻辑×DPI/96)` 单次换算；锚点仍以 96 逻辑值核对，物理像素为逻辑×缩放。真实 100/125% 系统缩放与 RDP 待实机。

## 4. 实际字体（OPS_DEBUG_FONTS，96/120/144 一致）

| 角色 | 请求首选 | 实际生效 |
| --- | --- | --- |
| UI 标签（含简中） | Microsoft YaHei UI | Microsoft YaHei UI |
| 品牌 OpsTool | Segoe UI | Segoe UI |
| 等宽（SQL/JSON/终端/行号/数字） | Consolas | Consolas |

回退探测：`microsoft yahei`=未装、`courier new`=可用（等宽回退）、`segoe ui`/`microsoft yahei ui`/`consolas`=已装。测量与绘制同源（`GetTextFaceW` 读回实际字体）。

## 5. 命令、退出码与关键输出

| 命令 | 退出码 | 关键输出 |
| --- | --- | --- |
| `go build ./...` | 0 | — |
| `go vet ./...` | 0 | — |
| `go test ./...` | 0 | 全部包 `ok`，无 FAIL |
| `go run ./cmd/opstool -smoke -render gdi` | 0 | PASS Win32 GDI：workbench visible, SQL editors highlighted, 3000 UI callbacks |
| `go run ./cmd/opstool -smoke -render d2d` | 0 | PASS Direct2D：2 SQL editors highlighted, 3000 UI callbacks |
| `go run ./cmd/opstool -render gdi -paintprobe` | 0 | RESULT=PASS；全窗重绘 delta=20；空白移动 delta=0；GDI 句柄 45→44 |
| `go run ./cmd/opstool -render gdi -keyboardprobe` | 0 | RESULT=PASS；六模块焦点链 blank_labels=0 |
| `GOARCH=amd64 go build ./cmd/opstool` | 0 | x64 构建成功 |
| `GOARCH=386 go build ./cmd/opstool` | 0 | x86 构建成功 |

真实 vs 模拟覆盖：本机（Win11 内核）amd64 实测 GDI/D2D 冒烟与探针；DPI 96/120/144 为**模拟**（`-forcedpi`）；Win7 SP1 / Win10 / Win11 各自实机、RDP、跨屏、中文 IME、屏幕阅读器——**待实机**。

## 6. 未达项与待裁决（详见 INTEGRATION）

1. **真实多 DPI / RDP / 跨屏**：本机 150%，其余档为模拟。需实机逐档记录字体实际名、图标实像素、命中区。
2. **Win7 SP1 / Win10 独立实机**：仅本机 Win11 内核。需按镜像构建 x64/x86 候选并跑冒烟。
3. **中文 IME 组合与屏幕阅读器**：需实机输入法与辅助技术。
4. **参考图「灰色桌面 + 白卡片」外框**：原生单窗 GDI 无桌面卡片阴影与浮层圆角投影；已按现窗外壳实现浅底分层，建议 Codex 裁决是否引入无边框卡片外框（影响窗口非客户区/阴影，属公共外观改动）。
5. **表格表头大小写**：参考图为大写+字距；本项目规范为 12/18 600 常规大小写，按规范实现，差异已定点说明。
