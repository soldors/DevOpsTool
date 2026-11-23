# V1407 · INTEGRATION（SQL 宽表键盘选择与系统剪贴板）
- start `v14-V1407-start`=V1405-end；end `v14-V1407-end`。无新增生产源码。
- 接口：`visibleRowOrder`/`clampCatalogOffset`/abs-row（v7）、copy（`ui_followup_sql_rowcopy`）、`TestLiveLoopback`；DevTools R03 索引映射对照。
- 复验：`go test -run 'TestV803|TestV905|TestFollowupCopy|TestCSV|TestD26' -v`；`OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopback`。待实机：系统剪贴板/前台。
