# V709 · INTEGRATION（窗口兼容、原型校准和交付验收）

## 五包起止索引（本线真实审查边界）

| 包 | start | end | 报告 |
| --- | --- | --- | --- |
| V701 | `v7-V701-start` b6aea55 | `v7-V701-end` 66360fb | reports/deepseek/v7/V701/ |
| V703 | `v7-V703-start` 66360fb | `v7-V703-end` 39e9381 | reports/deepseek/v7/V703/ |
| V705 | `v7-V705-start` 39e9381 | `v7-V705-end` 0f32f04 | reports/deepseek/v7/V705/ |
| V707 | `v7-V707-start` 0f32f04 | `v7-V707-end` 676e831 | reports/deepseek/v7/V707/ |
| V709 | `v7-V709-start` 676e831 | `v7-V709-end`（本包 HEAD） | reports/deepseek/v7/V709/ |

## 全量源码改动（本线 v7-deepseek，相对 v7-ui-baseline=b6aea55）

- 新增：`ui_v7_sql_catalogrefresh_windows.go(+_test)`、`ui_v7_sql_selection_windows.go(+_test)`、`ui_v7_sql_find_windows.go(+_test)`、`ui_v7_a11y_windows.go(+_test)`。
- 修改：`cmd/opstool/live_catalog_windows.go`（刷新入口/`catalog-refresh`/偏移钳制）、`cmd/opstool/ui_v6_sql_find_windows.go`（选区保存/恢复）、`cmd/opstool/native_windows.go`（+findSavedSel/findHadUserSel/uiaExperimental 字段）。
- 未改：GLM 页面文件、共享 `interaction/app/main/hit/ops`（路由由 Codex 接线）、构建与依赖。

## 动作与最小接线（需 Codex）

- V701：`catalog-refresh` → `dispatch: case "catalog-refresh": d.refreshCatalogLevel(d.app.currentSession())`。
- V705：`sql-find-input/next/prev/close` 输入路由 + Ctrl+F/Esc（见 V705 INTEGRATION）。
- V703：可选采用 `buildExportSnapshot` 冻结顺序；绝对行选择持久化需在共享 `viewState` 加字段。
- V707：`WM_GETOBJECT` + `IRawElementProviderSimple` provider（实验/按需，默认 GDI）。

## 兼容边界

- 稳定接口未变：`nativePainter`/`colorToken`/`layout.workArea`/`paintModule`/`paintHistoryTable`/`drawPlusGlyph`/`drawChevron`/`drawSearchGlyph`/`hitRegistry`；`toolbarHeight=48`/`sqlToolStripHeight=32` 隔离；`catalogPageSize=6`。
- 安全边界保持：只读（`target.ReadOnly=true`）、目标冻结、凭据遮蔽、SSH 主机信任、SFTP 覆盖确认、审计（其实现均未改）。

## 复验顺序（按影响）

1. 两线合并后：`go build/vet/test ./...` + GDI/D2D 冒烟 + paintprobe/keyboardprobe。
2. 六模块 × 两主题 × 紧凑 × x64/x86 构建复跑。
3. 接线后复验：catalog-refresh、查找键盘路由、UIA 实验入口；核 `-live` 授权库刷新/只读。
4. Win7 SP1 / Win10 / RDP / 跨屏 / 真实 IME / 读屏 / 前台剪贴板 实机项。

## 待 Codex 裁决

- 实验 UIA 默认启用与否（建议保持实验/按需）。
- 是否采纳 `buildExportSnapshot` 冻结导出顺序；`viewState` 增 `SelectedAbs` 以持久化绝对行选择。
