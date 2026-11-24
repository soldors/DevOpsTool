# C30 · 第二轮 Core 终验

Status: PASS
Evidence: INJECT|checks/c30-before-contract-targeted.log
Evidence: INJECT|checks/c30-before-contract-full.log
Evidence: BUILD|checks/c30-targeted.log
Evidence: BUILD|checks/c30-full-tests.log
Evidence: BUILD|checks/c30-vet.log
Evidence: BUILD|checks/c30-builds.log
Evidence: BUILD|checks/c30-stress.log
Evidence: LOOPBACK|checks/c30-loopback-amd64.log.b64
Evidence: LOOPBACK|checks/c30-summary.txt
Evidence: LOCAL|checks/c30-loopback-exits.txt
Evidence: LOCAL|checks/c30-test-exits.txt

## 验收

基于 C29 检查点复跑四包定向、全量测试、全量 vet、amd64/386 构建、CPU 1/2/4 取消/提交压力及 PG16 快照到 CSV 真链路，最终均退出 0。

首轮门禁发现既有 `postgres_test.go` 仍断言无时区时间截到毫秒；按 C18 的微秒保留契约更新为 `.123456` 后，定向与全量通过。修前失败日志保留。

## 命令与退出码

```text
go test ./internal/core/result ./internal/core/export ./internal/core/sqltext ./internal/adapters/postgres -count=1 # 0
go test ./... -count=1 # 0
go vet ./... # 0
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o .build-night30/opstool-amd64.exe ./cmd/opstool # 0
GOOS=windows GOARCH=386 CGO_ENABLED=0 go build -o .build-night30/opstool-386.exe ./cmd/opstool # 0
go test ./internal/core/export -run '^(TestDay27C5|TestNight30C6)' -count=50 -cpu=1,2,4 # 0
OPSTOOL_PG_LIVE=1 OPSTOOL_N30_C15_EVIDENCE_DIR=<repo>/reports/core/night-v30/C30/checks go test -tags live ./internal/adapters/postgres -run '^TestNight30Live$/^C15$' -count=1 -v # 0
```

环境：Windows、Go 1.26.1、amd64/386、隔离 PG16.3。常规全量不含 live 标签；Race 仍受 C45 工具链缺项限制。
