# V1003 · INTEGRATION（SQL 运行会话、宽表和 CSV 前台闭环）

## 包起止与范围

- start：`v10-V1003-start` = `d6a743a`；end：`v10-V1003-end`
- 本包无生产源码改动（v9 已接通 SQL 标签/导出，本包以 LOOPBACK/INJECT/LOCAL 复核）；证据仅 `reports/deepseek/v10/V1003/`。

## 关键接口 / 契约

- `runCurrent`/`stopCurrent`/`exportCSV`/`writeCSV`（ops，Codex）；`buildExportSnapshot`（v7）；`resultRowCopyText`（v8）；`visibleRowOrder`/`clampCatalogOffset`（v7）；`decideCloseRunning`/`lateEventBelongsTo`（v9）。
- 真实库验收：`OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopback`。

## 共享接线（Codex）

- 导出走 `ops_windows.go exportCSV`（snapshot 先取 + liveExport Cancel）；关窗聚合在 Codex。本线未改共享，仅复核与建议（见各 checks）。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
$env:OPSTOOL_PG_LIVE='1'; go test -tags live ./internal/adapters/postgres -run TestLiveLoopback -v
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
```

## 待实机

- 前台原生另存为对话框、系统剪贴板读回、关窗任务收尾（D1037/D1040/D1052/D1054）。
