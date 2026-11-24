# C10 · 多架构与竞争验证

Status: PASS
Evidence: BUILD|checks/c10-package-amd64.log
Evidence: BUILD|checks/c10-full-tests-amd64.log
Evidence: BUILD|checks/c10-vet-amd64.log
Evidence: BUILD|checks/c10-builds.log
Evidence: BUILD|checks/c10-stress-cpu-matrix.log
Evidence: BUILD|checks/c10-stress-386.log
Evidence: LOCAL|checks/c10-race-attempt.log
Evidence: LOCAL|checks/c10-race-cgo-attempt.log
Evidence: LOCAL|checks/c10-env.txt

## 结论

在 C9 提交 `95bcfab7dff4f7a2d5d9ec9dfcdb6cc358563a9f` 上完成三包定向、全量测试、全量 vet、Windows amd64/386 构建与 C5 取消/提交压力矩阵，全部执行项退出码为 0。C10 未修改生产代码。

Go race detector 属于本机工具链缺项，不宣称已做 race 验证：默认 `CGO_ENABLED=0` 时 Go 拒绝 `-race`；显式启用 cgo 后因 PATH 中没有 gcc 而构建失败。两项失败均为工具链前置条件，不是测试断言失败。

## 命令、环境与退出码

环境见 `checks/c10-env.txt`：Windows x64、Go 1.26.1 windows/amd64、`CGO_ENABLED=0`，无 gcc；交叉构建目标为 windows/386。

```text
go version                                                               # 0
go env GOOS GOARCH CGO_ENABLED                                            # 0
go test ./internal/core/result ./internal/core/export ./internal/core/sqltext -count=1
# amd64: 0
GOARCH=386 go test ./internal/core/result ./internal/core/export ./internal/core/sqltext -count=1
# 386: 0
go test ./... -count=1                                                    # 0
go vet ./...                                                               # 0
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o .cache/c10-build/opstool-amd64.exe ./cmd/opstool
# 0
GOOS=windows GOARCH=386 CGO_ENABLED=0 go build -o .cache/c10-build/opstool-386.exe ./cmd/opstool
# 0
go test ./internal/core/export -run '^TestDay27C5' -count=100 -cpu=1,2,4   # 0
GOMAXPROCS=1 go test ./internal/core/export -run '^TestDay27C5' -count=100 # 0
GOARCH=386 go test ./internal/core/export -run '^TestDay27C5' -count=100 -cpu=1,2,4
# 0
go test -race ./internal/core/result ./internal/core/export ./internal/core/sqltext -count=1
# 2: -race requires cgo
CGO_ENABLED=1 go test -race ./internal/core/result ./internal/core/export ./internal/core/sqltext -count=1
# 1: C compiler "gcc" not found
```

## 验收范围

- 定向测试覆盖 C1 短行、C2 提交顺序、C3 分词、C4 时间、C5 阶段、C6 比较、C7 属性、C8 CSV 字节互操作，amd64 与 386 均通过。
- `go test ./... -count=1` 全量通过，包含命令入口及适配器既有测试；不是仅跑 Core 三包。
- 全量 `go vet ./...` 退出码 0，日志无诊断。
- 两个架构均生成非空 Windows 可执行文件；产物只保留在本地 `.cache/c10-build/`，未提交二进制。
- C5 压力矩阵在 amd64 CPU 1/2/4、单核 GOMAXPROCS=1 与 386 CPU 1/2/4 下各重复 100 次。测试采用阶段门闩而非墙钟睡眠，覆盖取消、截止、原目标、临时文件、重试、Close 等待与单一终态。

## 环境缺项

Race 复跑需要可用 C 工具链。补齐 gcc 等编译器并将 `CGO_ENABLED=1` 后，可执行上方两条 `-race` 命令；当前只能确认常规测试和压力矩阵通过，不能据此推断无数据竞争。

## 可复跑

从工作树 `D:/Codes/DevOpsTool/.cache/day-v27/core` 按命令顺序执行即可。原始 stdout/stderr 与退出码保存在本目录 `checks/` 下的对应日志。
