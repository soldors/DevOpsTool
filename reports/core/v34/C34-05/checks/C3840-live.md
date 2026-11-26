# C3840 · 真库启动入口 — PARTIAL(TARGET)
已验：离线入口 `go test ./internal/adapters/postgres -run 'Live'` 在缺少 `OPSTOOL_PG_*` 时会跳过而非失败（可由日志确认）。
缺项：真实 PostgreSQL 启动入口与凭据。
最短复跑：设置 `OPSTOOL_PG_HOST/PORT/DB/USER/PASS` 后运行同一命令。


