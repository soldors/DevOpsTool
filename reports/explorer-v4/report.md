# SQL 对象浏览器 v4（按 HTML 原型重构）

main 分支工作树 `D:/Codes/DevOpsTool/.cache/sql-editor-review`。

## 结构
- 新增 `cmd/opstool/sql_explorer_v4_windows.go`：268px 面板四区（43 标题栏 / 搜索区 / 弹性内容 / 底部三段切换栏）、三视图（对象/收藏/历史）、行模型 + 虚拟滚动 + 搜索过滤 + 收藏/历史动作。
- 新增 `cmd/opstool/sql_explorer_v4_icons_windows.go`：全部图标用 GDI+ 路径绘制（折叠箭头、文件夹、表/视图/函数/过程/触发器、数据库、星标、时钟、放大镜、刷新、加号），关闭 `▸ ▾ ★` 等字体字符。
- `paint_sql_windows.go`：explorer 模式改走 `paintExplorerV4`（`explorerV4` 开关，生产窗口创建时启用；旧渲染保留给既有回归用例）。
- `sql_explorer_windows.go`：会话新增 `tab/fav/hist/status/started` 状态；浏览终态记录连接健康与往返延迟，移除环境分组的绘制路径。
- `sql_explorer_actions_windows.go`：新增 `explorer-tab` / `explorer-select` / `explorer-select-conn` / `explorer-star` / `explorer-fav` / `explorer-hist` 动作与可测试的 helper（`v4SetTab` 等）。
- `ops_windows.go`：执行 SQL 时写入历史；`newExplorerQuery` 同样记录。

## 视觉与交互要点
- 连接节点：双行（名称 + 状态灯 + `host:port` + 延迟胶囊），驱动徽章 PG/MY/MS/OR/RD 渐变，选中 accent-soft + 3×20 左侧指示条。
- 目录/叶子：16px 递进缩进、矢量文件夹/类型图标、右侧计数胶囊；Hover 时计数位置淡出为收藏星标。
- 底部切换栏：三等分按钮，选中 accent-soft + accent 文字/图标 + 强调边框。
- 搜索：对象视图显示，实时过滤并自动展开命中分支；无结果时居中图标 + “没有匹配的对象”；切换收藏/历史自动隐藏搜索区。
- 底部状态栏/顶栏宽度不变；对象树加载、右键菜单、双击插入、`explorer-more`/`explorer-retry` 全部沿用既有路径。

## 验证
```
go test ./... -count=1 -timeout 900s → 17 包 ok / 0 FAIL
go vet ./...                          → 0
.\scripts\build.ps1 -Arch all         → dist x64/x86 生成
-smoke -render gdi                    → x64=0 / x86=0
```
新增用例 `sql_explorer_v4_windows_test.go`：面板几何（43/29/30/缩进 26-42-58）、双主题令牌、驱动徽章、计数格式、行模型与过滤/空态、收藏切换与祖先展开、历史记录、生产绘制命中区（3 个 tab + 刷新/新建/搜索/连接）与选中指示条像素、深色 + 150% DPI 绘制边界。

## 截图（生产绘制路径，离屏内存 DIB）
- `reports/explorer-v4/shots/light-objects.png`
- `reports/explorer-v4/shots/dark-objects.png`
- `reports/explorer-v4/shots/light-favorites.png`
- `reports/explorer-v4/shots/light-history.png`
- `reports/explorer-v4/shots/light-objects-150dpi.png`

## 与原型的差异 / 未完成
- 字号使用现有字体族最近档位（标题 13、名称 12、次要 11、等宽 13），未逐项创建 12.5/10/9.5/8.5 专用字体；如需像素级对齐需新增字体档。
- Hover 星标与行内「更多」按钮已接线（`explorer-star` / `explorer-menu`），但截图为静态离屏渲染，未包含 Hover 帧。
- 收藏/历史为空时的空态、历史按天分组标签（今天/昨天）已实现数据结构，但历史分组标题目前用时间胶囊表达，未单独绘制“今天/昨天”小标题。
- 面板默认宽度仍由既有可拖拽侧栏决定（布局常量未改 268）；如需强制默认 268，需要同步调整 `layoutSQL` 初始值与拖拽夹取。
