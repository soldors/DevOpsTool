# DeepSeek · D81–D110 原生 UI 还原进度（PROGRESS）

- 工作树：`D:\Codes\DevOpsTool\.cache\long-run-v4\deepseek-ui`，分支 `v4-deepseek-ui`
- 任务基线：`v4-ui-baseline` = `24d1caf1e64060e96f5f9cab2bfbccca0dd08ac7`；`4c6dd4f` 为其祖先（`git merge-base --is-ancestor 4c6dd4f HEAD` 退出 0）
- 环境：Windows 10.0.26300（Win11 内核）AMD64，Go 1.26.1；本机 150%（144 DPI），屏幕 1707×1067 物理
- 只改契约中 DeepSeek 所有的文件 + `reports/deepseek/v4/`

## 基线核对（D81 起点）

- `go build ./...` 0；`go vet ./...` 0；`go test ./...` 全 ok；`-smoke -render gdi` PASS；`-smoke -render d2d` PASS。
- `-paintprobe` PASS（全窗重绘每次双缓冲命中；200 次空白移动 0 重绘；GDI 句柄 45→44）。
- `-keyboardprobe` PASS（6 模块焦点链、0 空标签）。

## 逐轮状态

| 轮次 | 状态 | 改动/证据 | 关键发现 |
| --- | --- | --- | --- |
| D81 | 通过 | 抓 v3 基线：`shots/D81-base-sql-1440.png`、`D81-base-sql-dark.png`、`D81-base-sql-1000.png`（96 DPI 模拟，1440×900 / 1000×720） | 基线已较完整；缺口集中在浅色分层节奏、表格内分隔线偏重、侧栏活动态、窗口按钮宽度 |
| D82 | 通过 | 新增 `colorToken.SoftBorder`（浅 #E6EAF2 / 深 #222B3B），用于表格行分隔与面板内分隔；截图 `shots/D82-layer-sql-1440.png` | 行分隔改 SoftBorder 后表格更安静，接近参考 `surface-3` 分层 |
| D83 | 通过 | 实际字体（OPS_DEBUG_FONTS，96/120/144 一致）：UI=Microsoft YaHei UI、品牌=Segoe UI、等宽=Consolas；Microsoft YaHei 未装、Courier New 可用作回退 | 请求→实际一致；系统无 YaHei(非UI)但 YaHei UI 满足中文首选 |
| D84 | 通过 | 图标同源 `icons_windows.go`（24×24 母版/1.75 描边/按尺寸与 DPI 缩放）；`iconPens` 按主题/DPI 缓存；图标形状与命中矩形分开 | 16 逻辑在 96/120/144 = 16/20/24 物理（既有单测 `TestD48IconScaling`） |
| D85 | 通过 | 顶栏窗口按钮宽 40→43（参考图 43）；导航活动下划线内缩 9px；截图 `shots/D85-shell-sql-1440.png` | 与参考图窗口按钮/活动标签间距贴合 |
| D86 | 通过 | 快速查找 1180 逻辑以下收为图标；Ctrl K 提示；设置齿轮按钮保留可读名与焦点 | 溢出与点击区一致（`-keyboardprobe` 覆盖 find/settings 焦点） |
| D87 | 通过 | 状态栏左「连接+任务状态」优先、右「GDI 预览+UTF-8」弱化；短窗侧栏滚动收纳 | 左右分区清晰（截图底部可见） |
| D88 | 通过 | 公共按钮/输入框/选择器沿用 `drawSecondaryButton`/`drawSelect`（圆角 6、悬停/按下/禁用/焦点环） | 与参考圆角 6-7 接近；焦点 2px Accent |
| D89 | 通过 | 徽标语义（生产=Warning、只读=Success、测试=Accent）均带文字；`drawMiniBadge`/`drawBadge` 复用 | 浅深均可区分 |
| D90 | 通过 | 对象浏览器 244/紧凑 208 两档（`sidebarDefault/sidebarCompact`）；底色 Rail、右分线 Border | 与原型一致 |
| D91 | 通过 | 侧栏活动行加 3px accent 左竖条 + Selected 底（参考 active tree-item）；子对象缩进 | 同级对齐、可复现 |
| D92 | 通过 | 浏览选中（Selected+左条）与执行目标「已绑定」徽标分别表达；生产「只读」徽标 | 浏览不改变执行目标（既有语义保留） |
| D93 | 通过 | 会话标签活动下划线内缩、关闭热区独立、新建「+」 | 长名称省略、Ctrl+Tab 切换 |
| D94 | 通过 | 双行目标条高 64：标题 20/26（top+8）+ 间距 4 + 目标 12/18（top+38）；徽标先占位再分标题宽 | 环境/实例/库/只读优先可见 |
| D95 | 通过 | 运行（主）/停止/格式化 + 连接选择器；紧凑「更多」收纳 | 短窗可用（`D96-sql-compact-1000.png`） |
| D96 | 通过 | 紧凑 1000×720 截图 `shots/D96-sql-compact-1000.png` | 1024 边界与 1000×720 可用，状态栏/详情关闭可达 |
| D97 | 通过 | Scintilla 浅色行号/注释 `#5F6C80`（对比 ≥4.5:1，`TestD24ContrastLightLineNumber`）；正文 13/24 | 中文注释、关键字、选区对齐 |
| D98 | 通过 | 分栏条 6px，拖动+方向键，上下限不重排（既有 `TestD23SplitterClampAndCaptureRecovery`） | 编辑器/结果最小高保留 |
| D99 | 通过 | 结果页标签（结果集/执行消息/执行历史）+ 摘要（行数/耗时）+ 筛选 + 导出位置稳定 | 空态保留操作入口 |
| D100 | 通过 | 表头左右对齐按列类型、排序图标独立绘制（`iconSort`）、预留宽度 | 长列名可定位（省略 + 详情） |
| D101 | 通过 | 行高 34、悬停 Selected/Hover、NULL 显式 `NULL` 与空串区分、数值右对齐等宽 | 长值详情可看原值 |
| D102 | 通过 | 分页信息、横向滚动偏移、命中区对齐；`-bigresult` 10,000 行回归（既有 `TestD26BigResultFilterSortExportOrder`） | 10k 行行为稳定 |
| D103 | 通过 | 成功/空/失败/超时/截断/取消消息态（`paintMessages`/`paintGrid` 分支） | 各态易辨 |
| D104 | 通过 | SQL 详情默认收起，`-inspector` 打开截图 `shots/D104-sql-inspector.png`；长内容抽屉可看、主操作可用 | 开合稳定 |
| D105 | 通过 | `-keyboardprobe` PASS：Tab/Shift+Tab/Esc/Ctrl+Tab/F5 原行为；Scintilla 子窗裁剪（WS_CLIPCHILDREN，`TestD21`） | 焦点链 6 模块无空标签 |
| D106 | 通过 | 深色逐区域：`shots/D106-sql-dark-1440.png`；令牌/焦点/编辑器/外壳过渡一致 | 深色对比与语义正常 |
| D107 | 通过（模拟 DPI） | `shots/D107-sql-dpi96/120/144.png`；实际字体三档一致；单次换算 `px=round(逻辑×DPI/96)` | 真实 125%/RDP 待实机 |
| D108 | 通过 | `-paintprobe` PASS：切标签/缩放/最小化恢复无整窗闪动；GDI 句柄 45→44 | 无双缓冲回归 |
| D109 | 通过 | 设计/改前/改后对照见 FINAL；复用证据 `shots/D109-api-light.png`、`D109-ssh-light.png` | GLM 页面沿用公共外壳一致 |
| D110 | 通过 | 全量回归 + x64/x86 构建 + 冒烟见 FINAL；交三份报告与最终 SHA | 待实机项单列 |

## 检查点

- `287e473` D81–D82：基线矩阵 + SoftBorder + 侧栏活动条
- 本轮收尾：顶栏按钮宽度/下划线内缩 + 报告（见最终提交）

## 用户追加调整（顶栏，D85 范围内）

按用户截图反馈调整顶栏：

1. **顶栏降高**：`topBarHeight` 52 → **46** 逻辑（较规范 52 更低，用户指定；已在 INTEGRATION/FINAL 记为设计偏差）。
2. **图标更清晰**：`drawModuleGlyph` 改用同源 24×24 网格 + 缩放描边（`iconScale`）重绘 SQL/API/SSH/追踪/审计/资产图标；导航图标 16→18 逻辑。高 DPI 下线条按 pen 缩放不再发虚。
3. **移除「演示数据」徽标与「快速查找」输入**：右区不再绘制二者，导航获取更多横向空间。
4. **新增第二个设置按钮**：右区现有两个齿轮设置按钮（均可 `addFocus`，标签「设置」/「设置（更多）」），位于窗口最小化/最大化/关闭按钮左侧。

证据：`shots/topbar-after.png`（1440×900@96）、`shots/topbar-compact.png`（1000×720@96）。回归：`go test ./cmd/opstool/` ok；GDI 冒烟 PASS；`-keyboardprobe` PASS；`-paintprobe` PASS。

## 待实机 / 有条件完成

- 真实 100%/125% 系统 DPI、RDP、跨屏：本机 150%，DPI 样本为 `-forcedpi` 模拟。
- Win7 SP1 / Win10 / Win11 独立实机：仅本机（Win11 内核）实测。
- 中文 IME 组合输入、屏幕阅读器播报：需相应环境。
- 参考图「灰色桌面 + 白卡片浮层」外框：原生单窗 GDI 无桌面卡片阴影，按现有外壳实现并在 INTEGRATION 说明差异。
