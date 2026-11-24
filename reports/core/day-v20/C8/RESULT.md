# C8 · 非有限数值与排序回退一致性

Status: PASS
Evidence: INJECT|checks/c8-before-amd64.log
Evidence: INJECT|checks/c8-after-amd64.log
Evidence: INJECT|checks/c8-regression-amd64.log
Evidence: INJECT|checks/c8-regression-386.log
Evidence: INJECT|checks/c8-package-amd64.log
Evidence: INJECT|checks/c8-package-386.log
Evidence: INJECT|checks/c8-benchmark-amd64.log
Evidence: BUILD|checks/c8-vet-amd64.log
Evidence: INJECT|checks/c8-review-before-amd64.log
Evidence: BUILD|checks/c8-review-fix-amd64.log
Evidence: BUILD|checks/c8-review-fix-386.log
Evidence: BUILD|checks/c8-review-package-amd64.log
Evidence: BUILD|checks/c8-review-vet-amd64.log
Evidence: BUILD|checks/c8-review-benchmark-amd64.log

## 修复前缺陷

逐对回退文本比较不能形成总序。同一组输入中同时出现：

- `2 < 10`（精确数值比较）；
- `10 < 1x`（文本回退）；
- `1x < 2`（文本回退）。

因此 `2 < 10 < 1x < 2`，稳定排序结果依赖输入顺序。`-Inf`、`0.0`、`-0` 也复现同类环。修复前断言退出码为 1，原始失败日志见 `c8-before-amd64.log`。

独立复审又定位两类残留：

- `parseDecimal` 允许多个小数点，`2..` 被误判为数值；`1p4`、`0x10` 只被 `big.Rat` 接受，跨解析路径逐对回退文本再次形成环。
- `2000e9223372036854775807` 的十进制数量级发生 int64 溢出，与 `0.1`、`1p4` 形成环，且巨大正数被排到小数之前。

新增语料在旧实现上的 41 次传递性违反及超长指数失败见 `checks/c8-review-before-amd64.log`。

## 冻结后的语义

- NULL 仍恒为最小。
- 可解析数值之间仍按 C1/C6 的精确十进制规则比较，同值不同表示相等。
- 数值域严格限定为十进制/科学计数法；`1p4`、`0x10`、`2..`、`1/2` 等进入不可解析文本类别，不再与另一数值解析路径混用。
- 指数超出 int64 或数量级运算溢出时，仅该值使用 `big.Int` 数量级；常规有限值仍走无分配 int64 快速路径。
- 升序时全部可解析数值排在不可解析文本之前；不可解析文本之间按原字符串 UTF-8 字节序比较。
- 降序整体反转，NULL 仍在最后；同值行保持原顺序。
- `NaN`、`Inf`、`-Inf`、空文本、空白文本、`1/2`、`1x` 等均不会与有限数值相等。
- 数值列的关系筛选 `Gt/Ge/Lt/Le` 使用与排序相同的总序；`Eq/Ne` 对不可解析值仍保留既有大小写不敏感文本匹配。
- 非数值列不改变：文本列 `2` 与 `10` 仍按字节序得到 `2 > 10`。

影响的数据类型仅限 `isNumericType` 现有范围：`int*`、`float*`、`numeric*`、`decimal*`、`serial`、`bigserial`、`money`、`oid`。公共接口和快照字段形状未变。行为变化仅在数值列中“可解析值与不可解析值”的相对位置：旧实现按文本交错，新实现按类别分区。

## 新增断言

- 28 个单元（含 NULL、有限值、同值表示、NaN/Inf、空文本、非法数字、多小数点、p/十六进制表示和超长指数）的穷举三元组检查反身性、反对称性和传递性。
- 混合升序的完整期望序列、稳定同值位次。
- 超长正负指数次序，以及 `2000e9223372036854775807 == 2e9223372036854775810` 等等价表示。
- 六种关系/等值筛选与比较总序逐对一致。
- NaN/Inf 不等于有限值；非法数值等值匹配保留大小写折叠。
- `int8/float8/numeric/decimal/money` 均使用数值总序，文本列回退不变。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestC8' -count=1 -v   # amd64: 0
go test ./internal/core/result -run '^(TestC1|TestC2|TestC6|TestC8)' -count=1 -v   # 0
GOARCH=386 go test ./internal/core/result -run '^(TestC1|TestC2|TestC6|TestC8)' -count=1 -v   # 0
go test ./internal/core/result -count=1   # amd64: 0
GOARCH=386 go test ./internal/core/result -count=1   # 0
go test ./internal/core/result -run '^$' -bench '^BenchmarkC6Wide' -benchmem -benchtime=5x -count=3   # 0
go vet ./internal/core/result   # 0
go test ./internal/core/result -run '^(TestC1|TestC2|TestC6|TestC8)' -count=1 -v   # 复审修复后 amd64: 0
GOARCH=386 go test ./internal/core/result -run '^(TestC1|TestC2|TestC6|TestC8)' -count=1 -v   # 0
```

C8 后 amd64 精确宽表基准为 26.7–28.7 ms/op、约 85.4 KB/op、98 allocs/op；正常有限值快速路径未增加分配。独立复审修复后复测为 33.6–37.6 ms/op、约 85.4 KB/op、98 allocs/op，仍快于同轮 float64 基线 68.2–71.5 ms/op。

## Codex 联调清单

- UI 网格与本地筛选统一调用 `CompareCells/MatchCell`，无需改窗口或路由。
- PostgreSQL `float4/float8` 的 `NaN/Infinity` 文本会进入不可解析类别；`numeric` 的有限精度文本仍进入精确数值类别。
- 若产品要求 NaN/Inf 按数据库专门次序排列，应另行定义类型感知语义，不能恢复逐对文本回退。
- 当前数值域只接受严格十进制/科学计数法；`p` 指数、十六进制和分数不是数据库数值文本契约，按不可解析文本处理。
