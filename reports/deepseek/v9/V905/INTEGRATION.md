# V905 · INTEGRATION（SQL 宽表、CSV 进度与文件完整性）

## 包起止与范围

- start：`v9-V905-start` = `54a2c79`；end：`v9-V905-end`
- 新增 `cmd/opstool/ui_v9_sql_export_windows.go(+_test)`；`reports/deepseek/v9/V905/`。未改 Codex 的 `ops_windows.go` / `internal/core/export`。

## 关键接口

- 本线（纯逻辑）：`exportProgressLabel`、`exportAcceptProgress`、`exportCanIgnoreCancel`、`exportReclickAction`（exportPhase 状态机）。
- 复用：`buildExportSnapshot`（v7 `ui_v7_sql_selection_windows.go`）、`writeCSV`（ops，Codex）、`export.Request/Progress` + `d.liveExport`（ops）。

## 需 Codex 接线的最小 diff（导出进度/取消 UI）

`ops_windows.go` exportCSV 已有 `liveExport` id + `Cancel` + toast。若需接入本线状态机：
```go
// 开始：d.exportUI = exportProgress{phase: exportRunning, rowsTotal: int64(len(rows)), runID: snap.runID}
// 进度事件：if exportAcceptProgress(d.exportUI, ev.RunID, p.RowsWritten) { d.exportUI.rowsWritten = p.RowsWritten; d.invalidate() }
// 再点击取消：if c,_ := exportReclickAction(d.exportUI); c { d.live.exports.Cancel(d.liveExport); d.exportUI.phase = exportCanceling }
// 终态：成功/done、失败/failed、取消/canceled
```
- 手测路线（失败/取消/成功）见 FINAL。

## 兼容边界

- 只读与导出公式保护不变（`csvEscape` 前置 `'`）；导出用既有结果快照不重跑（`TestV803ExportSnapshotNoRerun`）。`paintHistoryTable`/`layout.workArea` 未改。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV905|TestV803|TestCSV' -v
go test ./internal/core/export/ -run 'TestCSVEncodingAndBOM|TestCancelCleansTempAndNoTarget' -v
go run ./cmd/opstool -smoke -render gdi
```

## 待实机

- 前台另存为对话框、系统剪贴板、真实系统 DPI、真实回环 CSV 字节对照。
