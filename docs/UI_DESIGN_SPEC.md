# OpsTool 桌面 UI 规范

本文是桌面端视觉、交互和工程验收的规范真源。尺寸以 96 DPI 逻辑像素计，特别标注的物理像素除外。代码入口见 [设计令牌](../cmd/opstool/ui_tokens_windows.go) 和 [主题定义](../cmd/opstool/theme_windows.go)。

## 1. 布局与几何

- SQL、API、SSH、追踪、审计和资产的内容区贴齐客户区左右边缘。内容从顶栏下缘延伸到状态栏上缘，外距为 `OuterFramePad = 0`。搜索框、菜单、弹窗等内部控件可保留圆角。
- SQL、API、SSH 共用侧栏宽度。常规为 268，窗口逻辑宽度小于 1024 时为 208。模块切换或改变 DPI 后，分割线以同一逻辑宽度换算，默认位置的差值为 0 像素。
- 顶栏下缘、状态栏上缘和分栏边界使用 1 物理像素分隔线。分割线的拖动命中区宽 8 逻辑像素，悬停或拖动时画 3 物理像素的强调线。内部 SQL 编辑器与结果、API 请求与响应沿用同一规则。
- 侧栏搜索框、工作区首标签、工具栏及结果页签内边距为 12，树行左右留 8。Scintilla 与滚动条避开侧栏完整拖动热区，结果表格贴边。
- 零标签状态隐藏空标签条，在完整工作区居中呈现图标、标题、说明和主操作。存在有效目标时可显示目标胶囊，存在历史时呈现最近记录。快捷键必须能触发对应动作。
- 布局先算物理矩形，再复用于绘制、命中和子窗口。正确入口为 [computeLayout](../cmd/opstool/layout_windows.go)。禁止在 API、SSH 或 SQL 绘制函数另加外边距或对同一宽度重复调用 `px`。

## 2. 字体与字阶

| 角色 | 字号 | 字重 | 行高 |
| --- | ---: | ---: | ---: |
| `FontEmptyTitle` | 16 | 700 | 22 |
| `FontModalTitle` | 15 | 700 | 20 |
| `FontNav` / `FontNavActive` | 13 | 400 / 700 | 18 |
| `FontPanelTitle` | 13 | 700 | 20 |
| `FontBody` / `FontBodyBold` | 13 | 400 / 700 | 20 |
| `FontSub` | 12 | 400 | 18 |
| `FontGroup` | 11 | 400 | 16 |
| `FontBadge` | 10 | 700 | 14 |
| `FontKeycap` | 11 | 400 | 16 |
| `FontMono` | 13 | 400 | 20 |

正文、按钮、标签及一级菜单默认用 `FontBody`。状态栏、次级工具栏、快捷键说明用 `FontSub`。表格正文与表格等宽字在 96 DPI 下使用 12.5px（`makeStackFontTenths`），保证雅黑与等宽字笔画饱满。使用语义字体缓存，Windows 界面字体优先 Microsoft YaHei UI，字重仅可为 400 或 700。等宽字体优先 Cascadia Mono，缺失时回退 Consolas。字体质量按「字体渲染」设置映射为受控 `lfQuality` 集合：标准 `CLEARTYPE_NATURAL_QUALITY (6)`、锐利 `CLEARTYPE_QUALITY (5)`、柔和 `ANTIALIASED_QUALITY (4)`，默认 6；先铺实色背景，再绘制文字。禁止传入 500 或 600 字重。Scintilla 在系统支持时启用 DirectWrite 并同步 `FontQuality`，不可用时安全回退 GDI。

## 3. 双主题色板

| 用途 | 浅色 Indigo | 深色 Indigo |
| --- | --- | --- |
| 主工作区 `WorkspaceSurface` | `#FFFFFF` | `#161B23` |
| 左侧栏 `SidebarSurface` | `#F0F2F6` | `#0D1117` |
| 页面画布 `PageCanvas` | `#F6F7FB` | `#151B23` |
| 卡片表面 `CardSurface` / 悬停边框 `CardHoverBorder` | `#FFFFFF` / 强调色柔混 | `#1C2330` / 强调色柔混 |
| 卡片顶边高光 `CardTopHighlight` / 底边 `CardBottomEdge` | `#FFFFFF` / `#DBE2EC` | `#2C3546` / `#11161F` |
| 标签槽底 `TabStripBg` | `#F2F4F8` | `#10151E` |
| 表格斑马纹 `GridStripe` / `NULL` 标签底 `NullBadgeBg` | `#FAFBFD` / `#F1F5F9` | `#1A202B` / `#232B3A` |
| 行号槽 `EditorGutter` | `#FAFBFD` | `#1B2230` |
| 分栏线 `PaneDivider` | `#CBD2DE` | `#39465B` |
| 悬停与拖拽 `PaneDividerHover`（跟随强调色） | `#4F46E5` | `#7C78F8` |
| 顶栏与状态栏 | `#F6F7FB` | `#151A27` |
| 搜索框 | `#FFFFFF` | `#202733` |
| 通用面板表面 `Panel` | `#FFFFFF` | `#181E2D` |
| 工作区菜单、确认框与设置弹窗表面 | `#FFFFFF` | `#161B23` |
| 悬停 | `#ECEFF6` | `#222B3D` |
| 选中底色 | `#EDEEFF` | `#222643` |
| 发丝分隔线 | `#D8DEE9` | `#2A3449` |
| 强控件描边 | `#CBD5E1` | `#2F3A4E` |
| 主强调色 | `#4F46E5` | `#7C78F8` |
| 正文 / 辅助文字 / 次级文字 | `#0F172A` / `#334155` / `#475569` | `#E6ECF8` / `#A1AFC7` / `#8A97AC` |
| 成功文字 / 底色 | `#167356` / `#E0F5ED` | `#67D7AD` / `#16362F` |
| 警告文字 / 底色 | `#8A4D18` / `#F9EDDB` | `#EFC184` / `#3A2E23` |
| 危险文字 / 底色 | `#A92E42` / `#FCE9EC` | `#FF9DA1` / `#482932` |

业务绘制使用色板语义字段，例如 `p.col().Danger`，动态配色从 `activeTheme` 读取。业务文件禁止裸 RGB 或十六进制颜色。搜索框圆角外壳与原生 EDIT 内底必须消费同一个搜索底色。状态同时提供文字或图标，正文对比度目标为 4.5:1，控件边界及重要图标为 3:1。

## 4. 形状、抗锯齿与图标

统一使用 [SDF 绘制原语](../cmd/opstool/sdf_aa_windows.go) `FillAARoundedRect`、`StrokeAARoundedRect`、`FillAACircle`、`StrokeAACircle`、`DrawAALine`、`DrawAAPolyline`、`DrawSoftShadow`。覆盖率计算在 Go 中完成，32-bit DIB 交由 GDI 合成。业务层禁止直接调用 `RoundRect` 或 `Ellipse`。

新图标使用 16×16 逻辑网格和 1.5 像素圆头线帽，前景跟随当前语义状态。普通圆角为 6，菜单圆角为 8，弹窗圆角为 10。菜单与工具栏下拉项标准行高为 30，快捷键与辅助文字在同一行右对齐，徽标基准边长为 24。禁止为同一控件另设一套尺寸常量。

菜单及补全窗口的投影使用 [独立透明阴影层](../cmd/opstool/popup_shadow_windows.go)，不参与鼠标命中或键盘焦点。Tooltip 和 Toast 直接在画布上合成同一渐变。带遮罩的模态弹窗继续使用遮罩投影。

## 5. 控件与交互

- SQL、API、SSH、追踪的工作区标签栏高 40，标签高 31，贴底。标签栏使用 `TabStripBg` 槽底；激活项使用与下方工作区一致的 `WorkspaceSurface` 融入式底、加粗正文、顶部 2px 圆角胶囊强调条（左右内缩 8px），并打通下边分隔线，由 paintWorkspaceTab 统一绘制。模块导航和内容子页签保留原有样式。
- 表格偶数行使用 `GridStripe` 克制斑马纹，行号列使用 `EditorGutter` 底色，选中行左侧 2px 强调竖条，表头与数据列间使用 1px `SoftBorder` 竖分隔线；`NULL` 值使用 `NullBadgeBg` 圆角小标签。审计与资产状态徽标统一 20px 全圆胶囊 + 左侧 5px 语义小圆点。
- 公共空态由 `drawRichEmptyState` 统一：柔和圆形图标底 + 粗体标题 + 辅助说明 + 可选键帽，用于 SQL 零标签页、API 等待响应区、追踪空态与审计空态。首页监控折线下方使用 16%→0% 垂直渐变面积（共享 SDF 暂存 DIB），仅最新点绘制光晕 + 实心圆点。

- 底部三页签共用一个分段胶囊。次级工具按钮常态无框、无单独填色，悬停呈现圆角浅底。
- 弹窗复用 `ModalDialogFrame`，使用固定高度或锁定顶缘。确认框默认焦点在取消，关闭后焦点回到发起控件。禁止原生 `MessageBoxW`。
- 单行输入使用 `createFlatEdit` 与 `layoutFlatSingleLineEdit`。单行控件无 `ES_MULTILINE`，Tab 用于切换焦点，字符消息产生的 Tab 由子类吞掉。空文本占位词在 EDIT 子类 `WM_PAINT` 和 `WM_PRINTCLIENT` 中按主题绘制。
- 自绘视口和终端在自己的绘制区域画光标。禁止以主窗口为目标调用 `CreateCaret`。

## 6. 工程验收

使用 `CGO_ENABLED=0` 和仓库已有依赖，覆盖 Windows amd64/386、96–192 DPI 和两套主题。Win7 构建入口沿用项目 [README](../README.md)。验收时运行 [仓根命令](../AGENTS.md)，保留三个顶栏像素测试的严格断言。跨六模块与主题切换预热后，要求 `GR_GDIOBJECTS` 净增长不大于 0。门禁实现与白名单见 [TestUISpecGate](../cmd/opstool/zz_ui_spec_gate_test.go)。

专项验收运行 `go test -count=1 -v -run ^TestUIPolishAllModules$ ./cmd/opstool`，覆盖已有门禁、分段胶囊、工具栏、下拉菜单及阴影。
