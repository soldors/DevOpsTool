# C9 · 导出争用、关闭与任务隔离

Status: PASS
Evidence: INJECT|checks/c9-tests-amd64.log
Evidence: INJECT|checks/c9-stress-amd64.log
Evidence: INJECT|checks/c9-stress-386.log
Evidence: INJECT|checks/c9-package-amd64.log
Evidence: INJECT|checks/c9-package-386.log
Evidence: BUILD|checks/c9-vet-amd64.log
Evidence: INJECT|checks/c9-review-before-flaky.log
Evidence: BUILD|checks/c9-review-after-amd64.log
Evidence: BUILD|checks/c9-review-stress-1cpu-amd64.log
Evidence: BUILD|checks/c9-review-stress-1000-amd64.log
Evidence: BUILD|checks/c9-review-stress-cpu-matrix.log
Evidence: BUILD|checks/c9-review-stress-386.log
Evidence: BUILD|checks/c9-review-package-amd64.log
Evidence: BUILD|checks/c9-review-vet-amd64.log

## 结论

C9 为纯验收项，未发现需要修改生产代码的缺陷。`internal/core/export/concurrency_test.go` 新增五组可控时序断言；所有文件均在临时目录中，使用合成快照。证据字段修正后已重新生成 `checks/c9-tests-amd64.log`，以下结论仍以该次复跑为准。

- 同目标两个任务：暂停第一个任务在重命名提交点，让第二个任务先提交并核实完整 CSV；释放第一个后，最终文件完整变为第一个任务的内容。两个任务均成功，`Outcome.TransferID/Path/RowsWritten/Bytes` 各自归属正确，无 `.part` 残留。当前契约是“最后一次成功提交获胜”，不是同目标互斥。
- 不同目标：取消任务 A 的父 context，并取消一个不存在的 ID；A 保留旧目标且终态 canceled，B 不受影响并 succeeded。
- 关闭进行中的任务：`Close` 取消任务、等待退出，旧目标不变；关闭后 `Start` 与 `StartSync` 均返回 `ErrState`。
- 关闭发生在提交临界点：已经进入提交的任务仍 succeeded，文件完整替换；关闭不会把已提交任务改判为 canceled。
- `Start/Close` 竞争：预先保留一个进行中的任务，再并发发起 8 个 `Start` 与 `Close`。被接受的 ID 唯一且都有单一终态，未接受的 Start 只返回 `ErrState`，无临时文件残留。

相关生产入口为 `internal/core/export/export.go:81`（Start）、`:150`（Cancel）、`:160`（Close）、`:254`（提交重命名）。

## 复审修复的测试时序

初版三个测试在首行进度后才由测试线程取消/Close，大快照可能已先提交，导致断言偶发把 `succeeded` 误判为失败。`GOMAXPROCS=1 -count=100` 已实际复现，日志见 `checks/c9-review-before-flaky.log`。

修正仅改测试夹具，不改生产服务：

- 不同目标取消：首行进度回调等待测试线程按 TransferID 作出取消决策，再在导出 goroutine 内同步取消 A，确保下一行前观察到取消。
- Close 取消运行中任务：首行进度回调阻塞导出 goroutine；测试确认 `svc.closed` 已置位后释放回调，任务必然走取消收尾。
- Start/Close 竞争：初始任务同样阻塞在首行进度，Close 置位并取消后再释放，避免初始任务提前成功。
- 所有 gate 用 `sync.Once` 释放并注册 defer，失败路径不会遗留阻塞 goroutine。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestC9' -count=1 -v   # amd64: 0
go test ./internal/core/export -run '^TestC9' -count=50   # 0
GOARCH=386 go test ./internal/core/export -run '^TestC9' -count=10   # 0
go test ./internal/core/export -count=1   # amd64: 0
GOARCH=386 go test ./internal/core/export -count=1   # 0
go vet ./internal/core/export   # 0
GOMAXPROCS=1 go test ./internal/core/export -run '^TestC9' -count=1000   # 0
go test ./internal/core/export -run '^TestC9' -count=100 -cpu=1,2,4   # 0
GOARCH=386 go test ./internal/core/export -run '^TestC9' -count=100   # 0
go test -race ./internal/core/export -run '^TestC9' -count=1   # 2：CGO_ENABLED != 1
CGO_ENABLED=1 go test -race ./internal/core/export -run '^TestC9' -count=1   # 1：本机无 gcc
```

## 环境缺口

Race detector 未实际运行：默认环境关闭 cgo（`checks/c9-race-attempt.log`）；启用 cgo 后本机 PATH 中没有 `gcc`（`checks/c9-race-cgo-attempt.log`）。这不是测试失败，C9 的可控提交与关闭断言均已通过；已用单核 1000 次、CPU 1/2/4 各 100 次及 386 100 次压力测试替代，但不把 race detector 列为已验证。

## Codex 联调清单

- 无需修改导出生产代码、窗口或公共接口。
- UI 对同目标并发导出不应假设“先发起的任务最终获胜”；应以各自终态和 `Outcome.TransferID` 更新任务归属，文件内容以最后一次成功提交为准。
- 若后续要求同目标互斥或版本号覆盖，需要新增明确产品契约，不能仅依赖当前原子重命名。
