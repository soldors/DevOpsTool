# V1409 · INTEGRATION（SQL 多会话、目标绑定与恢复）
- start `v14-V1409-start`=V1407-end；end `v14-V1409-end`。无新增生产源码。
- 接口：`runCurrent`/`stopCurrent`/`lateEventBelongsTo`、`target.ReadOnly`、per-session 绑定；`TestLiveLoopback`（tags live）。
- 复验：`$env:OPSTOOL_PG_LIVE='1'; go test -tags live ./internal/adapters/postgres -run TestLiveLoopback -v`。待实机：前台确认框/网络恢复。
