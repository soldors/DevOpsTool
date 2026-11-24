# C20 · 数值排序热点

Status: PASS
Evidence: BUILD|checks/c20-benchmark-amd64.log
Evidence: BUILD|checks/c20-exits.txt

## 验收

新增同一 10000×20 纯数值夹具，测多键排序和范围筛选。排序约 27.1–27.9ms、3 allocs/op；筛选约 2.50–2.66ms、1 alloc/op。未发现新的重复解析/分配热点，生产代码未改；总序与身份由 C4/C21 回归覆盖。

## 命令与退出码

```text
go test ./internal/core/result -run '^$' -bench '^BenchmarkNight30C20' -benchmem -benchtime=200ms -count=3 # 0
```

环境：Windows amd64、Go 1.26.1、20 CPU；合成宽表。
