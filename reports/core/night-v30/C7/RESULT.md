# C7 · 同目标导出竞争

Status: PASS
Evidence: BUILD|checks/c7-tests-amd64.log
Evidence: BUILD|checks/c7-tests-386.log
Evidence: BUILD|checks/c7-stress-amd64.log
Evidence: LOCAL|checks/c7-exits.txt

## 验收

复用 `concurrency_test.go` 的 `TestC9SameTargetControlledCommitOwnership`，未修改生产代码。

两个不同快照交错提交同一目标：第二次提交先完成，读取目标得到完整 B 快照；释放第一次提交后得到完整 A 快照。每个 Outcome 的 TransferID、Path、RowsWritten、Bytes 与各自任务一致；旧目标被替换、无临时残留、每任务仅一次终态。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestC9SameTargetControlledCommitOwnership$' -count=1 -v       # amd64: 0
GOARCH=386 go test ./internal/core/export -run '^TestC9SameTargetControlledCommitOwnership$' -count=1 -v # 0
go test ./internal/core/export -run '^TestC9SameTargetControlledCommitOwnership$' -count=50 -cpu=1,2,4 # 0
```

环境：Windows、Go 1.26.1、amd64/386；临时目录、合成快照、确定性 Rename 闩锁。
