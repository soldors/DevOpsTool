# C3695 · 竞态检测 — PARTIAL(环境)
已验（INJECT）：C3686–C3690 的确定性竞态用例通过（取消/关闭/快速重试/慢消费者/连续终态）。
缺项：`go test -race` 需要 cgo 与 gcc；本机无 gcc（`cgo: C compiler "gcc" not found`），MSVC 不适用于 -race。
最短复跑：安装 mingw-w64 后 `set CGO_ENABLED=1 && go test ./internal/core/exec -race -count=1`。

