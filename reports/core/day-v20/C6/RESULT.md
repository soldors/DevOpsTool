# C6 · 万行宽表排序与筛选性能

Status: PASS
Evidence: INJECT|checks/c6-fixture.log
Evidence: INJECT|checks/c6-benchmark-amd64.log
Evidence: INJECT|checks/c6-benchmark-amd64-optimized.log
Evidence: INJECT|checks/c6-benchmark-386.log
Evidence: INJECT|checks/c6-final-regression.log
Evidence: BUILD|checks/c6-vet.log

## 固定夹具

- 10,000 行 × 20 列；c0=`int8`、c1=`numeric`、c2–c18=`int4`、c19=`text` 行标签。
- 输入包含 NULL、`2^53` 与 `2^53+1`、`0.1` 与 `0.10000000000000001`、相同值重复和科学计数。
- 操作固定为 `Sort(c0 asc, c1 desc) → Filter(c5 < 500) → Page(0,50)`；另断言末页与 `RowID`。
- 正确性断言确认精确路径把 `r00003` 排在 `r00001` 前，float64 基线把两者压成同值并保持原序；重复值 `r00002/r00004` 保持稳定。

## 性能结果

amd64，`-benchmem -benchtime=5x -count=3`：

| 实现 | ns/op 范围 | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| C1 前 float64 基线 | 70.8–73.3 ms | 约 85.4 KB | 98 |
| C1 后初始 big.Rat 精确实现 | 135.9–165.1 ms | 约 64.34 MB | 约 273.9 万 |
| C6 优化后精确实现 | 31.2–36.8 ms | 约 85.4 KB | 98 |

386，`-benchtime=2x`：float64 基线 99.4 ms/op、43.0 KB/op、99 allocs/op；精确实现 47.5 ms/op、42.9 KB/op、98 allocs/op。

## 优化

- 初始 `big.Rat` 每次比较都解析两个字符串，产生明确热点。
- 增加有限十进制/科学计数法的无分配快速路径：规范化符号、有效数字和十进制数量级后按数量级与补齐零的数字串比较。
- 异常格式仍回退 `big.Rat`；新增 22 个表示形式的两两对照，快速路径结果与 `big.Rat.Cmp` 完全一致。
- 优化后精确语义不变，amd64/x86 的 C1、C2、C6 定向回归和 result 包全量均通过。

## 命令与退出码

```text
go test ./internal/core/result -run '^(TestC1|TestC2|TestC6)' -count=1 -v   # amd64: 0
GOARCH=386 go test ./internal/core/result -run '^(TestC1|TestC2|TestC6)' -count=1 -v   # 0
go test ./internal/core/result -count=1   # 0
go test ./internal/core/result -run '^$' -bench '^BenchmarkC6Wide' -benchmem -benchtime=5x -count=3   # 0
GOARCH=386 go test ./internal/core/result -run '^$' -bench '^BenchmarkC6Wide' -benchmem -benchtime=2x -count=1   # 0
go vet ./internal/core/result   # 0
```

## DevTools 参考

C6 沿用 `8970b93` 的 `VisibleDataIndices` 行身份原则：排序/筛选只维护原始行索引置换，基准断言 `RowID/Index` 不随视图顺序变化。性能实现依据 OpsTool 当前 `CompareCells` 契约，未引入 DevTools 依赖。

## Codex 联调清单

- UI 网格和 `View.Sort` 都调用 `CompareCells`，因此自动获得快速路径；无需改窗口。
- 后续若支持 PostgreSQL `NaN/Inf` 或非十进制数值文本，由 C8 先明确顺序语义，再扩展快速路径或回退。
