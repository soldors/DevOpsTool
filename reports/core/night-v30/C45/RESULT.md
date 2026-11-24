# C45 · 第一轮构建补验

Status: PARTIAL
Evidence: BUILD|checks/c45-builds.log
Evidence: LOCAL|checks/c45-race-default.log
Evidence: LOCAL|checks/c45-race-cgo.log
Evidence: LOCAL|checks/c45-exits.txt

## 验收

- 386 live 标签三包编译（不运行测试）退出 0。
- Windows amd64/386 `CGO_ENABLED=0` 构建退出 0；二进制只留本地 `.build-night30/`。
- 默认 race 因 `CGO_ENABLED=0` 被 Go 拒绝（退出 2）；显式 cgo 因本机 PATH 无 gcc 构建失败（退出 1）。

## 命令与退出码

```text
GOARCH=386 go test -tags live ./internal/adapters/postgres ./internal/core/result ./internal/core/sqltext -run '^$' # 0
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o .build-night30/opstool-amd64.exe ./cmd/opstool # 0
GOOS=windows GOARCH=386 CGO_ENABLED=0 go build -o .build-night30/opstool-386.exe ./cmd/opstool   # 0
go test -race ./internal/core/result ./internal/core/export ./internal/core/sqltext ./internal/adapters/postgres -run '^$' # 2
CGO_ENABLED=1 go test -race ./internal/core/result ./internal/core/export ./internal/core/sqltext ./internal/adapters/postgres -run '^$' # 1
```

环境：Windows、Go 1.26.1、无 gcc。Race 未验证，需 Codex 提供 C 工具链后复跑。
