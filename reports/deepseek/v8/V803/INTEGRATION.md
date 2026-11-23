# V803 · INTEGRATION（只读 SQL 原生走查与结果导出）

## 包起止与范围

- start：`v8-V803-start` = `f6971a6`；end：`v8-V803-end`
- 新增 `cmd/opstool/ui_v8_sql_export_windows_test.go`；`reports/deepseek/v8/V803/`。未改生产源码，未触 GLM/共享。

## 关键接口（复用 + 本线验证）

- `writeCSV(ctx,path,cols,rows)`（`ops_windows.go`，Codex）：UTF-8 BOM + `csvEscape`（`=+-@` 前置 `'`）+ 临时文件原子写 + ctx 取消保留旧文件。
- `buildExportSnapshot(res,view) exportSnapshot{Columns,Rows,Order,RunID,Total}`（v7 `ui_v7_sql_selection_windows.go`）：冻结行序 + RunID，不重跑。
- `clampCatalogOffset` / `refreshCatalogLevel`（v7 `ui_v7_sql_catalogrefresh_windows.go`）：目录页回退 + 局部刷新去重。

## 共享接线（Codex）

- 导出走 `ops_windows.go`（共享）。若需“发起即冻结顺序”，可用 `buildExportSnapshot` 在建对话框前取 `Order/Rows`（最小 diff，见 V703 INTEGRATION）。自动回归：`go test -run 'TestV803|TestCSV|TestWriteCSV|TestV703'`。

## 兼容边界

- 只读（`target.ReadOnly=true`）、结果快照不可变；导出不重跑查询（`TestV803ExportSnapshotNoRerun`）。`paintHistoryTable`/`layout.workArea` 未改。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV803|TestV703|TestV701|TestCSV' -v
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -paintprobe
```

## 待实机

- 授权 PostgreSQL 只读回环（D592/D615）；原生另存为对话框（D607/D616）；真实系统剪贴板（→ V809 D696）。
