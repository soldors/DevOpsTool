# V809 · INTEGRATION（Windows 候选包与 SQL 发布前联审）

## 五包起止索引（本线真实审查边界）

| 包 | start | end | 报告 |
| --- | --- | --- | --- |
| V801 | `v8-V801-start` 9fbe2c6 | `v8-V801-end` f6971a6 | reports/deepseek/v8/V801/ |
| V803 | `v8-V803-start` f6971a6 | `v8-V803-end` efd07ed | reports/deepseek/v8/V803/ |
| V805 | `v8-V805-start` efd07ed | `v8-V805-end` 03d7626 | reports/deepseek/v8/V805/ |
| V807 | `v8-V807-start` 03d7626 | `v8-V807-end` bf80c7c | reports/deepseek/v8/V807/ |
| V809 | `v8-V809-start` bf80c7c | `v8-V809-end`（本包 HEAD） | reports/deepseek/v8/V809/ |

## 全量源码改动（本线 v8-deepseek，相对 v8-ui-baseline=9fbe2c6）

- 新增：`ui_v8_shell_geometry_windows_test.go`、`ui_v8_sql_export_windows_test.go`、`ui_v8_sql_input_windows.go(+_test)`、`ui_v8_a11y_windows.go(+_test)`。
- 修改：`cmd/opstool/native_windows.go`（+`uiaExperimental bool` 字段）。
- 未改：GLM 页面、共享 `interaction/app/main/ime/hit/ops`（路由由 Codex）。

## 共享接线（需 Codex）

- V801：无（几何/命中沿用）。
- V803：可选采用 `buildExportSnapshot` 冻结导出顺序（exportCSV 共享）。
- V805：`ime_windows`/`interaction` 组合提交经 `applyTextToFocus`；本线判定函数可被调用（详见 V805 INTEGRATION）。
- V807：`WM_GETOBJECT` + `IRawElementProviderSimple` provider（`enumerateA11y()` 为数据源；最小 diff 见 V807 INTEGRATION）。

## 自动回归触发条件

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV801|TestV803|TestV805|TestV807|TestV701|TestV703' -v
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
go run ./cmd/opstool -uia-probe
```

## 联审优先顺序

1. 接线后回归 `catalog-refresh`、查找键盘路由、`sql-find-input`/`filter`/`sql-obj-search` 组合提交。
2. UIA provider WM_GETOBJECT（默认关，GDI 回退）。
3. 两线合并：六模块 × 两主题 × 紧凑 × x64/x86 + GDI/D2D 冒烟。
4. Win7 SP1 / Win10 / RDP / 跨屏 / 真实 IME / 读屏 / 原生对话框 实机。

## 待 Codex 裁决

- UIA 默认启用与否（建议保持实验/按需，默认 GDI）。
- 是否采用 `buildExportSnapshot` 冻结顺序 / 为绝对行选择在 `viewState` 增字段。

## 兼容边界

- 稳定接口未变：`layout.workArea`/`paintModule`/`paintHistoryTable`/`hitRegistry`/`toolbarHeight=48`/`sqlToolStripHeight=32`/`catalogPageSize=6`。安全边界（只读、凭据遮蔽、SSH 信任、下载覆盖确认、审计）实现未改。
