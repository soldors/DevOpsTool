# C49 · 数值负零

Status: PASS
Evidence: BUILD|checks/c49-tests-amd64.log
Evidence: LOCAL|checks/c49-exits.txt

## 验收

新增 `-0`、`0.00`、`-0e100`、极小正负数、前导零负数用例：三种零等值且稳定并列；极小负数小于零；严格十进制总序保持。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestNight30C49' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；合成快照。生产代码未改。
