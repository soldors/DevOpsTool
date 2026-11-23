# V609 · INTEGRATION（原生窗口兼容与交付验收）

## 五包起止索引（本线真实审查边界）

| 包 | start | end | 报告 |
| --- | --- | --- | --- |
| V601 | `v6-V601-start` 8ae23c8 | `v6-V601-end` 57b5392 | reports/deepseek/v6/V601/ |
| V603 | `v6-V603-start` 57b5392 | `v6-V603-end` 32a2bbc | reports/deepseek/v6/V603/ |
| V605 | `v6-V605-start` 32a2bbc | `v6-V605-end` ff93e00 | reports/deepseek/v6/V605/ |
| V607 | `v6-V607-start` ff93e00 | `v6-V607-end` 580497b | reports/deepseek/v6/V607/ |
| V609 | `v6-V609-start` 580497b | `v6-V609-end`（本包 HEAD） | reports/deepseek/v6/V609/ |

## 全量源码改动（本线 v6-deepseek，相对 v6-ui-baseline=8ae23c8）

- 新增：`ui_v6_sql_objactions_windows.go(+_test)`、`ui_v6_sql_connpicker_windows.go(+_test)`、`ui_v6_sql_grid_windows_test.go`、`ui_v6_sql_find_windows.go(+_test)`、`ui_v6_a11y_windows.go(+_test)`。
- 修改：`cmd/opstool/paint_sql_windows.go`（搜索框/清除/空态、conn-open 按钮、conn picker 叠加、find bar）、`cmd/opstool/native_windows.go`（+connPicker/+find 字段）、`internal/editor/editor_windows.go`（+Pane.SetSelection）。
- 未改：GLM 页面文件、`interaction/app/main/hit`（共享路由由 Codex 接线）、构建与依赖。

## 共享接线（需 Codex 完成，逐包 INTEGRATION 有最小 diff）

- V601：`applyTextToFocus`/`applyBackspaceToFocus`/`dispatch` 增 `sql-obj-search*`、`conn-open/conn-pick/conn-close`。
- V605：`sql-find-input/next/prev/close` 输入路由 + Ctrl+F 打开 + Esc 关闭。
- V607：可访问树接入 COM UIA 服务端（实验/按需启用，默认 GDI）。

## 兼容与边界

- 稳定接口未变：`nativePainter`/`colorToken`/`layout.workArea`/`paintModule`/`paintHistoryTable`/`drawPlusGlyph`/`drawChevron`/`drawSearchGlyph`/`hitRegistry`；`toolbarHeight=48`（共享）/`sqlToolStripHeight=32`（SQL 专用）隔离。
- 安全边界保持：只读、目标冻结、API 秘密遮蔽、SSH 主机信任、SFTP 覆盖确认、审计（均未改其实现）。

## 合并后应复跑

```powershell
cd D:\Codes\DevOpsTool\.cache\long-run-v6\deepseek-ui
go build ./...; go vet ./...; go test ./...
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -smoke -render d2d
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
# 双架构
$env:GOARCH='amd64'; go build -o dist/x64.exe ./cmd/opstool; $env:GOARCH='386'; go build -o dist/x86.exe ./cmd/opstool; $env:GOARCH='amd64'
```

## 待 Codex 裁决 / 待实机

- 接线三段输入路由（V601 搜索、V605 查找、V607 UIA）。
- 待实机：Win7 SP1/Win10 独立、RDP、跨屏、真实系统 DPI、真实 IME、读屏、真实剪贴板（见各包 FINAL 与上面 7 个 PARTIAL）。
