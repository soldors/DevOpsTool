# C50 · 终态订阅归属

Status: PASS
Evidence: BUILD|checks/c50-tests-amd64.log
Evidence: LOCAL|checks/c50-exits.txt

## 验收

新增三任务订阅重放：规范 `xfers-` ID、每任务首事件 running、终态一次且为最后事件；两个成功、一个取消，按 ID 可区分，无双终态或终态后进度。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestNight30C50' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；临时文件与合成快照。
