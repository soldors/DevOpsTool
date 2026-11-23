# V1205 · INTEGRATION（SQL 真库执行恢复与 CSV 文件验收）

## 包起止与范围

- start：`v12-V1205-start`=`f7df0bd`；end：`v12-V1205-end`
- 无新增生产源码（复用 v7/v8/v9 SQL/导出/copy + v11 真库接线）；证据 `reports/deepseek/v12/V1205/`。

## 关键接口（复用）

- 运行/取消：`runCurrent`/`stopCurrent`/`lateEventBelongsTo`；只读 `target.ReadOnly`。
- 宽表：`visibleRowOrder`/`clampCatalogOffset`/abs-row(v7)；`buildExportSnapshot`。
- CSV：`writeCSV`（BOM/转义/原子写，Codex ops）、`internal/core/export` tests。
- 真库：`OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopback`。

## 复验命令

```powershell
go build ./...; go vet ./...; go test ./...
$env:OPSTOOL_PG_LIVE='1'; go test -tags live ./internal/adapters/postgres -run TestLiveLoopback -v
go test -run 'TestV803|TestV905|TestCSV' -v
```

## 待实机

- 前台另存为对话框/取消回焦、系统剪贴板读回、真实超时、前台实录（PARTIAL）。
