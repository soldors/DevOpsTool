# C6 · 高误码数据与宽表性能

Status: PASS
Evidence: BUILD|checks/c6-fixture-amd64.log
Evidence: BUILD|checks/c6-benchmark-before-amd64.log
Evidence: BUILD|checks/c6-benchmark-after-amd64.log
Evidence: BUILD|checks/c6-benchmark-after-386.log
Evidence: BUILD|checks/c6-after-amd64.log
Evidence: BUILD|checks/c6-after-386.log
Evidence: BUILD|checks/c6-stress-amd64.log
Evidence: BUILD|checks/c6-package-amd64.log
Evidence: BUILD|checks/c6-vet-amd64.log
Evidence: LOCAL|checks/c6-env.txt

## 固定夹具与正确性

新增 10,000 行 × 20 列夹具：c0=`int8`、c1=`numeric`、c2–c18=`int4`、c19 行标签。c1 混合 NULL、相邻大整数、高精度小数、普通科学计数、NaN/Inf、空串、非法数字、多小数点、`p` 指数和超长指数。

`TestDay27C6MixedFixtureAssertions` 核实 `2^53+1`、`0.10000000000000001`、非法值分类、超长指数次序及排序/筛选后的 RowID/Index。既有 `TestC8NumericOrderingProperties` 继续穷举验证反对称、传递性和稳定语义。

## 可定位热点与优化

旧 `compareNumericTextTotal` 在两侧解析失败后，再调用 `isNumericText` 重解析两侧。含超长指数的比较会重复构造 `big.Int`，产生明显分配热点。

现在 `compareNumericTextTotal` 每侧只调用一次 `parseDecimal`，直接按“双方有效 / 单侧有效 / 双方无效”分类；删除未再使用的 `isNumericText`。常规有限值和非法文本语义不变。

## amd64 结果

`-benchmem -benchtime=5x -count=3`：

| 操作 | 优化前 ns/op | 优化后 ns/op | 优化前 B/op / allocs | 优化后 B/op / allocs |
| --- | ---: | ---: | ---: | ---: |
| 混合宽表排序 | 25.8–28.7 ms | 24.7–26.7 ms | 约 2.93 MB / 105,035 | 约 2.71 MB / 97,135 |
| 混合范围筛选 | 2.43–2.62 ms | 2.33–2.59 ms | 423,608 / 12,381 | 约 423,609 / 12,381 |

排序分配约下降 7.5%，主要来自超长指数比较的重复解析。范围筛选的分配主要来自极端指数本身，本轮没有新增解析缓存，避免改变快照契约或引入复杂生命周期。

386 优化后：排序 54.6 ms/op、2.14 MB/op、104,749 allocs/op；范围筛选 4.62 ms/op、302 KB/op、13,002 allocs/op。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestDay27C6' -count=1 -v   # 0
go test ./internal/core/result -run '^$' -bench '^BenchmarkDay27C6Mixed' -benchmem -benchtime=5x -count=3   # 优化前/后 amd64: 0
GOARCH=386 go test ./internal/core/result -run '^$' -bench '^BenchmarkDay27C6Mixed' -benchmem -benchtime=3x -count=1   # 0
go test ./internal/core/result -run '^(TestDay27C6|TestC8NumericOrderingProperties)' -count=100   # 0
go test ./internal/core/result -count=1   # 0
go vet ./internal/core/result   # 0
```

环境：Windows、Go 1.26.1；amd64 与 386。

## Codex 联调清单

- 仅优化 result 包内部比较路径，公共接口和快照不变。
- 极端指数仍按需分配 big.Int；若未来出现真实热点，再评估解析缓存，不在本轮扩大改动。
