# V1311 · INTEGRATION（10k 宽表、CSV 原生保存与文件一致性）
- start `v13-V1311-start`=V1309-end；end `v13-V1311-end`。无新增生产源码。
- 接口：`visibleRowOrder`/`clampCatalogOffset`/abs-row（v7）、`buildExportSnapshot`（冻结）、`writeCSV`（BOM/转义/原子写，Codex ops）、`TestCSVEncodingAndBOM`/`TestCancelCleansTempAndNoTarget`（internal/core/export）。
- 复验：`$env:OPSTOOL_PG_LIVE='1'; go test -tags live ./internal/adapters/postgres -run TestLiveLoopback -v`；`go test -run 'TestV803|TestV905|TestCSV' -v`。待实机：前台另存为/剪贴板。
