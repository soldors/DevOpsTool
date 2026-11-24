# C52 · 同步失败与异步并发

Status: PASS
Evidence: BUILD|checks/c52-tests-amd64.log
Evidence: LOCAL|checks/c52-exits.txt

## 验收

两个异步导出交错：第一个在 Sync 闩锁处注入失败，第二个同步成功并先完成；失败方保留旧目标，成功方文件完整，ID/终态/临时清理独立。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestNight30C52' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；临时文件与合成快照。
