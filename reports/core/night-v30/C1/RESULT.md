# C1 · 快照形状异常

Status: PASS
Evidence: INJECT|checks/c1-before-amd64.log
Evidence: BUILD|checks/c1-after-amd64.log
Evidence: BUILD|checks/c1-after-386.log
Evidence: BUILD|checks/c1-package-amd64.log
Evidence: BUILD|checks/c1-vet-amd64.log
Evidence: LOCAL|checks/c1-env.txt
Evidence: LOCAL|checks/c1-exits.txt

## 修复

`internal/adapters/postgres/snapshot.go:58` 在正常 `buildSnapshot` 入口拒绝值数多于字段定义的异常行，返回 `ErrInternal` 且不暴露部分快照；`:61` 按字段数补齐短行/空行，缺值为 `Value=nil/Text=""`。值读取失败和流错误仍返回错误，不把已读前缀当完整结果。

复用 `snapshot_test.go` 的 `fakeRows`、`fd/intFD/target` 夹具。新增测试覆盖短行、空行、多值、解码失败和流失败。

## 命令与退出码

环境：Windows、Go 1.26.1；amd64/386；`CGO_ENABLED=0`。

```text
go test ./internal/adapters/postgres -run '^TestNight30C1SnapshotShapes$/^extra_values' -count=1 -v
# 修复前 amd64: 1，snapshot.go:60 索引越界 panic
go test ./internal/adapters/postgres -run '^TestNight30C1SnapshotShapes$' -count=1 -v
# amd64/386: 0
go test ./internal/adapters/postgres -count=1   # 0
go vet ./internal/adapters/postgres              # 0
```

原始退出码汇总见 `checks/c1-exits.txt`。未使用外部服务或生产数据。
