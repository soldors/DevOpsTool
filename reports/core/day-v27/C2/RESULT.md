# C2 · CSV 提交前落盘和失败保护

Status: PASS
Evidence: INJECT|checks/c2-before-amd64.log
Evidence: BUILD|checks/c2-after-amd64.log
Evidence: INJECT|checks/c2-success-summary.txt
Evidence: BUILD|checks/c2-regression-amd64.log
Evidence: BUILD|checks/c2-regression-386.log
Evidence: BUILD|checks/c2-stress-amd64.log
Evidence: BUILD|checks/c2-package-amd64.log
Evidence: BUILD|checks/c2-package-386.log
Evidence: BUILD|checks/c2-vet-amd64.log
Evidence: LOCAL|checks/c2-env.txt

## 缺陷与修复

原导出顺序为 `writeCSV → bufio.Flush → temp.Close → os.Rename`，没有 `temp.Sync()`。注入点就位后的修前测试实际记录到 `[flush close rename]`，Sync 失败注入不触发，Sync 后取消仍返回成功，见 `checks/c2-before-amd64.log`。

`internal/core/export/export.go` 现在按固定顺序提交：

1. `writeCSV` 写入临时文件；
2. `Flush` 把 bufio 缓冲提交到文件句柄；
3. 检查 context，禁止在 Sync 前取消/超时后继续落盘；
4. `Sync` 刷临时文件；
5. `Close` 关闭句柄；
6. 再次检查 context，覆盖 Sync 后、替换前取消；
7. 同目录 `os.Rename` 原子替换目标。

Flush/Sync/Close 任一失败都关闭句柄、删除 `.part`、保留旧目标并发布 `failed/ErrStorage`。取消或超时使用 `ErrCanceled/ErrTimeout`，不会发布成功。失败路径均先 Close 再 Remove，避免 Windows  sharing violation。

## 注入与真实文件验证

新增 `internal/core/export/commit_order_test.go`：

- 成功覆盖：阶段严格为 `flush,sync,close,rename`；真实旧目标 SHA256 从 `4daaa406…` 变为 `653a3e19…`，2 行、24 字节，见 `checks/c2-success-summary.txt`。
- Flush/Sync/Close 失败：分别注入错误，核实旧目标哈希不变、无 `.part`、单一失败终态；紧接重试成功且目标更新。
- Sync 前取消：Flush 后取消，阶段为 `flush,close`，不 Sync、不 Rename。
- Sync 后取消：阶段为 `flush,sync,close`，仍不 Rename，旧目标不变。
- 既有 C5 提交临界点和 C9 争用/关停回归全部通过。

## 命令与退出码

```text
OPSTOOL_C2_EVIDENCE_DIR=<repo>/reports/core/day-v27/C2/checks go test ./internal/core/export -run '^TestDay27C2' -count=1 -v   # 修前 amd64: 1
OPSTOOL_C2_EVIDENCE_DIR=<repo>/reports/core/day-v27/C2/checks go test ./internal/core/export -run '^TestDay27C2' -count=1 -v   # 修后 amd64: 0
go test ./internal/core/export -run '^(TestDay27C2|TestC5|TestC9)' -count=1 -v   # 0
GOARCH=386 go test ./internal/core/export -run '^(TestDay27C2|TestC5|TestC9)' -count=1 -v   # 0
go test ./internal/core/export -run '^TestDay27C2' -count=50   # 0
go test ./internal/core/export -count=1   # amd64/386: 0
go vet ./internal/core/export   # 0
```

环境：Windows、Go 1.26.1；amd64 与 386。

## DevTools 参考

参考 `8970b93` 的 `internal/exportio/exportio.go:45` `WriteAtomic`：成功侧严格 `Sync → Close → Rename`，失败侧 `Close → Remove`，临时文件位于目标同目录；`Sink.Write`（`:105`）在写入前检查 context。C2 采纳该顺序，并保留 OpsTool 自己的 CSV bufio、错误分类和事件契约。未引入 DevTools 依赖。

## 待测与 Codex 联调

- 本次验证真实文件系统上的 Flush/Sync/Close/覆盖与注入失败，未做断电或断电重启实验；不能据此声称极端断电持久性。
- 导出服务和前台无需改接口；UI 继续按 TransferID 消费终态。
