# DeepSeek · D81–D110 集成说明（INTEGRATION）

## 文件清单

| 类型 | 文件 | 所属 |
| --- | --- | --- |
| 修改 | `cmd/opstool/theme_windows.go` | 新增 `colorToken.SoftBorder`（浅 #E6EAF2 / 深 #222B3B），用于安静的内分隔 |
| 修改 | `cmd/opstool/paint_shell_windows.go` | 窗口按钮宽 40→43 逻辑；导航活动下划线内缩 9px |
| 修改 | `cmd/opstool/paint_sql_windows.go` | 侧栏活动行加 3px accent 左竖条（Selected 底） |
| 修改 | `cmd/opstool/paint_grid_windows.go` | 数据/历史行分隔改用 `SoftBorder`（quiet layering） |
| 新增 | `reports/deepseek/v4/{PROGRESS.md,FINAL.md,INTEGRATION.md,shot4.ps1,shots/*}` | 报告与证据 |

> 其余公共文件（font/icons/chrome/draw/layout/hover/paint_buffer/paint_probe/interaction/paint_inspector/live_catalog、`internal/editor/editor_windows.go`）沿用 v3 已有实现，本轮未破坏其接口。

## 公共契约（继续兼容）

- 仍使用：`nativePainter`（字体/画刷/iconPens/theme 字段与 `col()`/`rebuildFonts`/`release`）、`colorToken`（新增字段 `SoftBorder` 为**兼容扩展**，其余令牌值不变）、逻辑尺寸常量（`topBarHeight/sessionBarHeight/targetBarMinH=64/toolbarHeight/sidebarDefault=244/sidebarCompact=208/detailsWidth=320/tableRowHeight=34/splitterSize=6`）、`hitRegistry`、`moduleContext`、`layout.workArea`、`paintModule`、`paintHistoryTable`、`drawSecondaryButton`、`drawSelect`、`drawSearchField`、`condU32`、`condI32`、`drawCheckbox`、动作 ID。
- 新增图标入口 `icons_windows.go`（`iconSettings/iconDatabase/iconTable/iconFile/iconPlay/iconStop/iconSort/iconExport/iconDetail` 与 `iconScale`），`drawGearGlyph/drawDBGlyph/drawTableGlyph/drawFileGlyph/drawPlayGlyph/drawStopGlyph` 委托到同源实现，签名不变。
- **需协调确认的变化**：`colorToken` 增加 `SoftBorder` 字段（GLM 的 `paint_api/paint_ssh/paint_modules` 若构造字面量 `colorToken{}` 需带该字段或使用 `lightTheme/darkTheme` 变量；当前 GLM 页面读 `d.painter.col()`，不受影响）。

## 设计差异（来源 / 实现 / 依据 / 定位）

| 差异 | 设计来源 | 最终实现 | 依据与截图 |
| --- | --- | --- | --- |
| 桌面灰底 + 白卡片浮层阴影 | OpsMaster 参考 `--body-bg`/`--shadow-app` | 单窗 GDI 外壳：顶栏/侧栏 Rail 浅底、内容 Panel/Canvas 白、Border 分隔，无桌面卡片投影 | 原生无边框主窗已用 DWM 去边框；引入卡片阴影属公共外观变更，建议 Codex 裁决。见 `D85-shell-sql-1440.png` |
| 表头大写 + 字距 | 参考 `thead th` uppercase letter-spacing .6 | 12/18 600 常规大小写（规范） | `docs/ui-design-spec.md` 字体表；`D85-shell-sql-1440.png` |
| 表格行内分隔 | 参考 `surface-3` 轻线 | `SoftBorder`（#E6EAF2） | `D82-layer-sql-1440.png` |
| 侧栏活动态 | 参考 active tree-item 左 3px accent | 3px accent 竖条 + Selected 底 | `D82-layer-sql-1440.png` |
| 窗口按钮宽 | 参考 43 | 43 逻辑（命中区随之） | `D85-shell-sql-1440.png` |
| 顶栏高 | 规范 52；用户要求降低 | **46 逻辑**（用户追加要求，偏离规范 52，需 Codex 确认接受） | `shots/topbar-after.png` |
| 顶栏右侧 | 演示数据徽标 + 快速查找 + 设置 | 移除演示数据与快速查找；改为两个设置齿轮按钮 | `shots/topbar-after.png` |
| 模块图标 | 参考线性图标 | `drawModuleGlyph` 用同源 24×24 网格 + 缩放描边（`iconScale`），导航图标 18 逻辑 | `shots/topbar-after.png` |

## 合并复验（可复制）

```powershell
cd D:\Codes\DevOpsTool\.cache\long-run-v4\deepseek-ui
go build ./...; go vet ./...; go test ./...
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -smoke -render d2d
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
# 截图（需 build -o opstool_test.exe 后）
.\reports\deepseek\v4\shot4.ps1 -Out x.png -Extra "-module sql -size 1440x900 -forcedpi 96" -Full
```

合并后须重测：六个导航模块 × 两主题 × 紧凑布局（`-size 1000x720`）× DPI（`-forcedpi 96/120/144`）× x64/x86 构建；确认 GLM 页面沿用 `SoftBorder` 令牌后无编译/渲染回归；确认 `colorToken` 字面量处已补 `SoftBorder`。

## 兼容与边界（已核对）

- 保留：SQL 只读、目标冻结、独立会话、分栏、详情默认收起、NULL 与空串区分、CSV 导出一致性、防闪烁双缓冲、Scintilla 子窗裁剪、审计/认证/SSH/SFTP 状态语义（未改动其绘制文件）。
- 回归：`go test ./...` 全 ok；`-paintprobe`/`-keyboardprobe` PASS；GDI/D2D 冒烟 PASS。
- **未环境化验证**：真实 100%/125% 系统 DPI、RDP、跨屏；Win7 SP1/Win10 独立实机；中文 IME 组合；屏幕阅读器；参考图桌面卡片外框。

## 阻塞与跨线需求

- 无硬阻塞。参考图的「灰桌面 + 白卡片阴影外框」如需原生落地，涉及主窗非客户区/DWM 阴影等公共外观，属跨线外观决策，记录待 Codex 裁决；当前以现窗外壳 + 浅底分层达成接近的层级观感。
