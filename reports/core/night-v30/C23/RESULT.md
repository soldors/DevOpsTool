# C23 · CSV 多次导出状态隔离

Status: PASS
Evidence: BUILD|checks/c23-tests-amd64.log
Evidence: LOCAL|checks/c23-exits.txt

## 验收

复用既有并发夹具：不同目标的取消不影响成功任务；Close 取消活跃任务、等待回收并拒绝新 Start/StartSync；Start 与 Close 竞争时每个已接受 ID 仅一个终态，无重复 ID。

## 命令与退出码

```text
go test ./internal/core/export -run '^(TestC9DifferentTargetsCancelIsolation|TestC9CloseCancelsRunningAndRejectsNewTasks|TestC9StartCloseRaceTerminals)$' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；临时文件与合成快照。
