# D32-03 · INTEGRATION
- 所有权：本包仅新增 `cmd/opstool/ui_v32_sql_*_windows_test.go`，未改产品代码。
- 跨线：结果排序/筛选与 CSV 写入归 Core；本包按 `visibleRowOrder` 取可见顺序并复用其 CSV 契约（BOM/CRLF/转义/精度）。
  `internal/adapters/postgres` 回环用例（Ping/CSV 一致性）本轮复跑 pass，作为服务口径证据。
- 原生另存为与系统剪贴板缺项：需专用前台，复跑步骤见 D3471–D3475/D3465。
- UI 回环全链路：注入 `OPSTOOL_PG_*` 后运行 `-tags live ./cmd/opstool -run TestLiveWorkbenchPostgreSQL`（D3486）。
- 下一包 D32-04 从本包 end 继续。
