# DeepSeek · v5 集成说明（INTEGRATION）

## 文件清单

| 类型 | 文件 | 说明 |
| --- | --- | --- |
| 修改 | `cmd/opstool/theme_windows.go` | `targetBarMinH=0`；新增 SQL 专用 `sqlToolStripHeight=32`；`sidebarDefault 244→268`；`toolbarHeight` 保持 48（未改语义） |
| 修改 | `cmd/opstool/layout_windows.go` | `layoutSQL`：移除独立 targetBar 高度，`toolbar` 使用 `sqlToolStripHeight`，`targetBar` 置空位兼容 |
| 修改 | `cmd/opstool/paint_sql_windows.go` | 会话条合并 db-chip+执行；目标条空实现；矮工具行（停止/连接/光标）；编辑器去标题行；结果摘要合并入面板头 |
| 修改 | `cmd/opstool/paint_shell_windows.go` | 顶栏短标签 + 收窄导航宽；底栏精简（去 GDI 预览/重复编码/硬编码环境主机） |
| 修改 | `cmd/opstool/paint_grid_windows.go` | 结果工具行仅保留筛选（统计移至面板头） |
| 修改 | `cmd/opstool/native_windows.go` | Scintilla 内框上边距 34→6（编辑器无标题行） |
| 修改 | `cmd/opstool/interaction_windows.go` | 移除 `format` 动作分支 |
| 新增 | `reports/deepseek/v5/{PROGRESS,FINAL,INTEGRATION}.md`、`shots/*` | 报告与截图 |

未改动：GLM 页面文件（`paint_api/paint_ssh/paint_modules/paint_modules_impl/api_auth/api_env/conn_dialog/live_*` 等）、`ui_v4_modules_*_windows_test.go`、共享测试、`app_windows.go`、`main_windows.go`、`internal/core`、`internal/adapters`、`internal/winruntime`、`scripts`、依赖。

## 公共契约（继续兼容）

- 保留共享入口：`nativePainter`、`colorToken`、`paintModule`、`paintHistoryTable`、`drawPlusGlyph`、`drawChevron/drawChevronIcon`、`drawSearchGlyph`、`drawSecondaryButton`、`drawSelect`、`hitRegistry` 动作、主题令牌。
- **`toolbarHeight` 常量保持 48**，GLM 的 `TestG81TableRowAndToolbarAnchors` 仍通过。SQL 的矮工具行改用**本方新增** `sqlToolStripHeight=32`，仅 SQL 布局使用，不改变公共语义。**无需 GLM 配合**。
- `layout.workArea` 仍传完整非 SQL 客户区；各页内边距由各自绘制负责（本线改 SQL 内容边距为 12，与原型一致）。
- 动作 ID：SQL 保留 `run`（措辞「执行」）、`stop`、`conn`、`tab*`、`restab`、`export`、`filter`、`page`、`splitter`、`inspector` 等；删除 `format`（原仅模拟提示，无其他引用）。非 SQL 模块动作由各自文件维护。

## 设计差异（来源 / 实现 / 依据 / 定位）

| 差异 | 来源 | 实现 | 定位 |
| --- | --- | --- | --- |
| 顶栏高 46 | 规范 52；v4 起用户要求降高 | 46 | `after-sql-light.png` |
| 会话条含 db-chip + 执行 | HTML editor-tabs 右侧 db-chip + 主执行按钮 | 合并入 40 高会话条 | `after-sql-light.png` |
| 矮工具行 32 | HTML editor-toolbar | 停止+连接+光标单行 | `after-sql-light.png` / `after-sql-compact.png` |
| 结果摘要入面板头 | HTML `5 行 · 38 ms` 在 panel-head | `N 行 · ms` 于 tab 行右侧、导出左 | `after-sql-light.png` |
| 无桌面卡片阴影 | HTML 外层桌面/浏览器效果 | 原生单窗浅底分层 | 各截图 |
| db-chip 用文字绑定非“在线点” | acceptance：无可信连接状态用文字表达 | 生产琥珀文字+点（点仅表环境色，非在线） | `after-sql-light.png` |

## 合并复验（可复制）

```powershell
cd D:\Codes\DevOpsTool\.cache\long-run-v5\deepseek-ui
go build ./...; go vet ./...; go test ./...
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -smoke -render d2d
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
# 截图（先 go build -o opstool_test.exe ./cmd/opstool）
.\reports\codex\v4\capture.ps1 -Exe .\opstool_test.exe -Out out.png -Module sql -Theme light -Size 1440x900 -Dpi 96
```

合并后须重测：六导航模块 × 两主题 × 紧凑（1000×720）× DPI（96/120/144 模拟）× x64/x86 构建；确认 GLM 页面沿用短导航与精简底栏后无回归；确认 `sqlToolStripHeight` 未影响其他模块工具行（其他模块仍用 48）。

## 兼容与边界

- 已核对保持：标题栏拖动、双击最大化/还原、最小化、默认居中（native/chrome 未改）；Scintilla 中文输入/焦点/子窗裁剪；只读与目标冻结、CSV、审计等语义。
- 未环境化验证：真实 100/125% 系统 DPI、RDP、跨屏、Win7/Win10 独立实机、中文 IME、屏幕阅读器。

## 需 Codex 关注

- 顶栏 46 的规范偏差（沿用 v4 用户要求）请确认接受。
- 结果区「原值复制」当前经行详情/抽屉，如合并期需单列按钮请裁决。
- 六个非 SQL 页面的短导航/底栏继承由 GLM 页面在合并后统一核验。
