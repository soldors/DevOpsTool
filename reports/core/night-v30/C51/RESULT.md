# C51 · 进度稀疏边界

Status: PASS
Evidence: BUILD|checks/c51-tests-amd64.log
Evidence: LOCAL|checks/c51-exits.txt

## 验收

新增 1 行/每行、1000 行/每批、2500 行/每千行三组进度：发布点精确为 1、1000、1000/2000；最终 Outcome 行数/字节与文件一致，不依赖随机时序。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestNight30C51' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；临时文件与合成快照。
