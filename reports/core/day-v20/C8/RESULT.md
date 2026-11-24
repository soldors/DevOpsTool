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

## 修复前缺陷

逐对回退文本比较不能形成总序。同一组输入中同时出现：

- `2 < 10`（精确数值比较）；
- `10 < 1x`（文本回退）；
- `1x < 2`（文本回退）。

因此 `2 < 10 < 1x < 2`，稳定排序结果依赖输入顺序。`-Inf`、`0.0`、`-0` 也复现同类环。修复前断言退出码为 1，原始失败日志见 `c8-before-amd64.log`。

## 冻结后的语义

- NULL 仍恒为最小。
- 可解析数值之间仍按 C1/C6 的精确十进制规则比较，同值不同表示相等。
- 升序时全部可解析数值排在不可解析文本之前；不可解析文本之间按原字符串 UTF-8 字节序比较。
- 降序整体反转，NULL 仍在最后；同值行保持原顺序。
- `NaN`、`Inf`、`-Inf`、空文本、空白文本、`1/2`、`1x` 等均不会与有限数值相等。
- 数值列的关系筛选 `Gt/Ge/Lt/Le` 使用与排序相同的总序；`Eq/Ne` 对不可解析值仍保留既有大小写不敏感文本匹配。
- 非数值列不改变：文本列 `2` 与 `10` 仍按字节序得到 `2 > 10`。

影响的数据类型仅限 `isNumericType` 现有范围：`int*`、`float*`、`numeric*`、`decimal*`、`serial`、`bigserial`、`money`、`oid`。公共接口和快照字段形状未变。行为变化仅在数值列中“可解析值与不可解析值”的相对位置：旧实现按文本交错，新实现按类别分区。

## 新增断言

- 18 个单元（含 NULL、有限值、同值表示、NaN/Inf、空文本和非法数字）的穷举三元组检查反身性、反对称性和传递性。
- 混合升序的完整期望序列、稳定同值位次。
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
```

C8 后 amd64 精确宽表基准为 26.7–28.7 ms/op、约 85.4 KB/op、98 allocs/op；正常有限值快速路径未增加分配。

## Codex 联调清单

- UI 网格与本地筛选统一调用 `CompareCells/MatchCell`，无需改窗口或路由。
- PostgreSQL `float4/float8` 的 `NaN/Infinity` 文本会进入不可解析类别；`numeric` 的有限精度文本仍进入精确数值类别。
- 若产品要求 NaN/Inf 按数据库专门次序排列，应另行定义类型感知语义，不能恢复逐对文本回退。
