# C35 · 日期范围边界

Status: PASS
Evidence: BUILD|checks/c35-tests-amd64.log
Evidence: LOCAL|checks/c35-exits.txt

## 验收

复用 C34 文件中的 C35 用例：`date` 与无时区午夜表示按同一 UTC 时刻等值；`[2024-01-01,2024-01-02)` 边界排除次日；非法上界按时间总序排在可解析值之后，因此范围包含合法日期和按字节序更小的非法文本；NULL 不参与关系比较。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestNight30C35' -count=1 -v   # 0
```

环境：Windows amd64、Go 1.26.1；合成快照。生产代码未改。
