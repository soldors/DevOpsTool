# V1411 · INTEGRATION（宽表 CSV 导出、取消与文件原子性）
- start `v14-V1411-start`=V1409-end；end `v14-V1411-end`。无新增生产源码。
- 接口：`buildExportSnapshot`（冻结）、`writeCSV`（BOM/转义/原子写，Codex ops）、`visibleRowOrder`/`clampCatalogOffset`、`TestLiveLoopback`；DevTools WriteAtomic 对照。
- 复验：`OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopback -v`；`go test -run 'TestV803|TestV905|TestCSV' -v`。待实机：Win7 真实保存。
