# C28 · 分词速度与内存

Status: PASS
Evidence: BUILD|checks/c28-tests-amd64.log
Evidence: BUILD|checks/c28-benchmark-amd64.log
Evidence: BUILD|checks/c28-fuzz-amd64.log
Evidence: LOCAL|checks/c28-exits.txt

## 验收

固定 1000 条密集引号/重复 tag 脚本测执行时间与分配；200 条 E/dollar/注释脚本验证区间。有界 fuzz 10s 执行 802,073 次通过，无索引/UTF-8/定位失败。性能数字仅样本，不作为功能通过替代。

## 命令与退出码

```text
go test ./internal/core/sqltext -run '^TestNight30C28' -count=1 -v # 0
go test ./internal/core/sqltext -run '^$' -bench '^BenchmarkNight30C28' -benchmem -benchtime=200ms -count=3 # 0
go test ./internal/core/sqltext -run '^$' -fuzz '^FuzzDay27C7SplitAllRanges$' -fuzztime=10s # 0
```

环境：Windows amd64、Go 1.26.1；合成脚本。
