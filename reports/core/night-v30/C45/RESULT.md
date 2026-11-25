# C45 · 第一轮构建补验

Status: PASS
Evidence: BUILD|checks/c45-builds.log
Evidence: BUILD|checks/c45-race-zig-external.log
Evidence: LOCAL|checks/c45-race-zig-wrapper.go
Evidence: LOCAL|checks/c45-race-env.txt
Evidence: LOCAL|checks/c45-race-default.log
Evidence: LOCAL|checks/c45-race-cgo.log
Evidence: LOCAL|checks/c45-exits.txt

## 验收

- 386 live 标签三包编译（不运行测试）退出 0。
- Windows amd64/386 `CGO_ENABLED=0` 构建退出 0；二进制只留本地 `.build-night30/`。
- 使用本机 Zig 0.13.0 作为 cgo 编译器，并在最终外部链接阶段追加 Windows SDK `synchronization.lib`，四包完整 race 测试全部退出 0：
  - `internal/core/result`
  - `internal/core/export`
  - `internal/core/sqltext`
  - `internal/adapters/postgres`
- 原默认 `CGO_ENABLED=0` 与无 gcc 的失败日志保留，证明缺项已通过现有工具链补测，而不是跳过 race。

## 复跑方式

包装器源码见 `checks/c45-race-zig-wrapper.go`。它在编译阶段原样转发 `zig cc`，仅在最终链接阶段追加 SDK 同步库；`-linkmode=external` 确保 Go race 运行时由该链接器收尾。

```text
go build -o .build-night30/zigcc-wrapper.exe reports/core/night-v30/C45/checks/c45-race-zig-wrapper.go
CGO_ENABLED=1 CC=<repo>/.build-night30/zigcc-wrapper.exe go test -race -ldflags='-linkmode=external' ./internal/core/result ./internal/core/export ./internal/core/sqltext ./internal/adapters/postgres -count=1
# 0
```

环境：Windows、Go 1.26.1、Zig 0.13.0、Windows SDK 10.0.26100.0；未下载或安装新工具链。
