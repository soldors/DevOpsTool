# C3795 · 支持架构 race — PARTIAL(环境)
已验（INJECT）：C3791–C3794 的双目标并发、共享读者、联动取消、重复重试用例通过。
缺项：`-race` 需 cgo+gcc，本机无 gcc。
最短复跑：安装 mingw-w64 后 `set CGO_ENABLED=1 && go test ./internal/core/export -race -count=1`。


