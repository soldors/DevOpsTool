# C41 · CSV 高并发取消压力

Status: PASS
Evidence: INJECT|checks/c41-before-manual-deadline.log
Evidence: BUILD|checks/c41-stress-amd64.log
Evidence: BUILD|checks/c41-stress-386.log
Evidence: LOCAL|checks/c41-exits.txt

## 验收

在 CPU 1/2/4 与多个取消/截止点重复执行 C5/C6 阶段夹具。首轮压力暴露真实 deadline 可能在进入 Rename 前到期，导致“提交中截止”断言不稳定；已将提交阶段改为手动 deadline 上下文，仅在 Rename 入口触发，消除墙钟竞争。

最终 amd64 每轮 100 次、386 每轮 20 次均通过；旧目标、临时文件、错误类别、单一终态与提交所有权逐例断言。

## 命令与退出码

```text
go test ./internal/core/export -run '^(TestDay27C5|TestNight30C6)' -count=100 -cpu=1,2,4 # amd64: 0
GOARCH=386 go test ./internal/core/export -run '^(TestDay27C5|TestNight30C6)' -count=20 -cpu=1,2,4 # 0
```

环境：Windows、Go 1.26.1、amd64/386；临时文件、合成快照、确定性阶段闩锁。
