# C5 · CSV 提交流程

Status: PASS
Evidence: INJECT|checks/c5-success-summary.txt
Evidence: BUILD|checks/c5-tests-amd64.log
Evidence: BUILD|checks/c5-tests-386.log
Evidence: BUILD|checks/c5-stress-amd64.log
Evidence: LOCAL|checks/c5-exits.txt

## 验收

复用 `commit_order_test.go` 的 `c2InstallHooks` 与 `stage_boundary_test.go` 的同步/异步闩锁夹具，未修改生产代码。

- 成功路径实际阶段为 `flush,sync,close,rename`，旧目标 SHA256 改变，2 行/24 字节与 Outcome 一致。
- Flush/Sync/Close/Rename 注入失败均保留旧目标字节、清理 `.part` 并发布一次失败终态。
- 同步与异步入口覆盖取消前后阶段；失败后以同一目的地立即重试成功。
- TransferID 与终态归属、原文件保护及临时文件清理逐例断言。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestDay27C(2|5)' -count=1 -v       # amd64: 0
GOARCH=386 go test ./internal/core/export -run '^TestDay27C(2|5)' -count=1 -v # 0
go test ./internal/core/export -run '^TestDay27C(2|5)' -count=20 -cpu=1,2,4 # 0
```

环境：Windows、Go 1.26.1、amd64/386、`CGO_ENABLED=0`；临时目录与合成快照。真实哈希和阶段摘要见 `checks/c5-success-summary.txt`。
