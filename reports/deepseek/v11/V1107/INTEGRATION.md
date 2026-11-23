# V1107 · INTEGRATION（SQL 运行中恢复、宽表定位与 CSV 实际文件）

## 包起止与范围

- start：`v11-V1107-start`=`e805aa2`；end：`v11-V1107-end`
- 无新增生产源码（复用 v7/v8/v9 SQL/导出/copy）；证据 `reports/deepseek/v11/V1107/`。

## 关键接口（复用）

- 运行/取消：`runCurrent`/`stopCurrent`/`lateEventBelongsTo`（v9）；只读 `target.ReadOnly`。
- 宽表：`visibleRowOrder`/`clampCatalogOffset`/abs-row(v7)；`buildExportSnapshot`（冻结）。
- CSV：`writeCSV`（BOM/转义/原子写，Codex ops）、`TestCSVEncodingAndBOM`/`TestCancelCleansTempAndNoTarget`（internal/core/export）。
- 真库：`OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopback`。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
$env:OPSTOOL_PG_LIVE='1'; go test -tags live ./internal/adapters/postgres -run TestLiveLoopback -v
go test -run 'TestV803|TestV905|TestCSV' -v
```

## 待实机

- 前台另存为对话框/取消回焦、系统剪贴板读回、真实超时、前台实录（PARTIAL）。
