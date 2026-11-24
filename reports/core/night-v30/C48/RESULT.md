# C48 · 时间偏移异常用例

Status: PASS
Evidence: BUILD|checks/c48-tests-amd64.log
Evidence: LOCAL|checks/c48-exits.txt

## 验收

新增跨日半小时时区：`2024-01-02T01:45+05:30`、`2024-01-01T16:45-03:30` 与 `2024-01-01T20:15Z` 比较为同一时刻，Eq 筛选一致。

## 命令与退出码

```text
go test -tags live ./internal/adapters/postgres -run '^TestNight30C48' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；合成时间字符串，无需数据库连接。
