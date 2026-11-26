# C3837 · race 检测 — PARTIAL(环境)
已验：`go test ./internal/core/... ./internal/adapters/postgres/...` 649 用例全部通过（JSON 日志）。
缺项：`-race` 需要 cgo 与 gcc；本机 `cgo: C compiler "gcc" not found`。
最短复跑：安装 mingw-w64 后 `set CGO_ENABLED=1 && go test ./internal/core/... -race -count=1`。


