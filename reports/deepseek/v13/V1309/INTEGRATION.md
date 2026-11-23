# V1309 · INTEGRATION（SQL 目标绑定、取消与会话复原）
- start `v13-V1309-start`=V1307-end；end `v13-V1309-end`。无新增生产源码。
- 接口：`runCurrent`/`stopCurrent`/`lateEventBelongsTo`、`target.ReadOnly`、`visibleRowOrder`/`clampCatalogOffset`（v7）、`TestLiveLoopback`（internal/adapters/postgres, tags live）。
- 复验：`$env:OPSTOOL_PG_LIVE='1'; go test -tags live ./internal/adapters/postgres -run TestLiveLoopback -v`。待实机：前台确认框回焦。
