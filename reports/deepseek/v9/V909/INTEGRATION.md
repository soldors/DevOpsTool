# V909 · INTEGRATION（Windows 兼容与 SQL 候选版本）

## 五包起止索引（本线真实审查边界）

| 包 | start | end | 报告 |
| --- | --- | --- | --- |
| V901 | `v9-V901-start` 26d12b0 | `v9-V901-end` 38239d1 | reports/deepseek/v9/V901/ |
| V903 | `v9-V903-start` 38239d1 | `v9-V903-end` 54a2c79 | reports/deepseek/v9/V903/ |
| V905 | `v9-V905-start` 54a2c79 | `v9-V905-end` 0f5f3b6 | reports/deepseek/v9/V905/ |
| V907 | `v9-V907-start` 0f5f3b6 | `v9-V907-end` da771d7 | reports/deepseek/v9/V907/ |
| V909 | `v9-V909-start` da771d7 | `v9-V909-end`（本包 HEAD） | reports/deepseek/v9/V909/ |

## 全量源码改动（本线 v9-deepseek，相对 v9-ui-baseline=26d12b0）

- 新增：`ui_v9_sql_ime_windows.go(+_test)`、`ui_v9_sql_session_windows.go(+_test)`、`ui_v9_sql_export_windows.go(+_test)`、`ui_v9_a11y_windows.go(+_test)`。
- 未改：GLM 页面、共享 `interaction/app/main/ime/hit/ops`（路由由 Codex）；无生产行为变更（新增皆纯逻辑 + 测试）。

## 共享接线（需 Codex，逐包最小 diff 见各包 INTEGRATION）

- V901：输入组合提交接入（v8 `applyIMECommit` 已就位，本线判定可调用）。
- V903：关运行标签确认 `decideCloseRunning`；迟到终态 `lateEventBelongsTo`。
- V905：导出进度/取消 UI 状态机 `exportProgressLabel/exportAcceptProgress/exportReclickAction`。
- V907：`WM_GETOBJECT` + provider 映射（`enumerateA11y` + `a11yParent/ChildAt/ScreenBounds/VisibleTree/ScaleRect`），默认 GDI。

## 候选与校验

- 标准 x64：`A90F48..17B12F`；x86：`CCCE05..84F5DA6`（同一源码 HEAD，本机 GDI/D2D 冒烟 PASS）。
- Win7 候选：需 `scripts\build.ps1 -Win7 -GoExe <patchGo>`（本机补丁 Go 缺失，PARTIAL）。

## 合并后复验顺序

1. `go build/vet/test ./...` + GDI/D2D 冒烟 + paint/keyboard 探针。
2. 接线后：`-uia-probe`、WM_GETOBJECT provider（Inspect/读屏）、导出进度、关运行标签确认。
3. 六模块 × 两主题 × 紧凑 × x64/x86 构建复跑。
4. Win7 SP1 / Win10 / RDP / 跨屏 / 真实 DPI / IME / 读屏 / 授权 PG 实机。

## 需 Codex 裁决

- UIA provider 默认启用与否（建议实验/按需，默认 GDI）。
- 是否将本线各纯逻辑判定并入共享 handler（输入/关标签/导出进度/provider 导航）。

## 兼容边界

- 稳定接口未变：`layout.workArea`/`paintModule`/`paintHistoryTable`/`hitRegistry`/`toolbarHeight=48`/`sqlToolStripHeight=32`/`catalogPageSize=6`；只读/凭据遮蔽/SSH 信任/下载覆盖确认/审计实现未改。
