# C58 · 故障恢复的磁盘摘要

Status: PASS
Evidence: BUILD|checks/c58-tests-amd64.log
Evidence: LOCAL|checks/c58-exits.txt

## 验收

注入 Sync 失败后旧目标 SHA256/字节不变、无 `.part`；恢复后同一目的地重试成功，以新 SHA256、字节数和独立 CSV reader 三种口径对账一致。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestNight30C58' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；临时文件与合成快照。
