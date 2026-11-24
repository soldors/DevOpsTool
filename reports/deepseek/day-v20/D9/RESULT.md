# D9 · 高精度数值排序与结果显示对照 · RESULT

Status: PASS

Evidence: INJECT|checks/D9-numsort-tests.log

## 结论

- **显示（本线 `formatNumber`）精确**：`0.123456`→原样、`9223372036854775807`→`9,223,372,036,854,775,807`、`9999999999999999999.5`→`9,999,999,999,999,999,999.5`、`-0.001`→`-0.001`、`123456789012345678`→分组——不丢精度、不强制两位（PASS）。
- **发现共有 result 服务真实缺陷（交 Codex，本线不改）**：`internal/core/result.CompareCells`→`parseNumeric` 用 `strconv.ParseFloat(…,64)`，对大整数/高精度小数精度丢失：
  - `CompareCells("9007199254740993","9007199254740992","int8") == 0`（2^53+1 与 2^53 判相等，应 +1）；
  - `CompareCells("0.10000000000000001","0.1","numeric") == 0`（应 +1）。
  - 影响：网格按数值列排序时相邻大整数/高精度小数被判相等 → `SliceStable` 保原序但**非真实排序**。极小负数/普通值仍正确（`-0.001 < 0`、`2 < 10` 通过）。
- 按任务约定"共有比较逻辑只提最小复现"——本项交付**最小复现 + 建议**给 Codex，未改共有代码。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1。受控合成单元格（无真实回环依赖即可复现，float64 行为确定）。

## 已验（INJECT，`checks/D9-numsort-tests.log`，3 PASS）

- `TestD20NumberDisplayExact`：显示值精确（大整数/高精度小数/极小负数/分组）。
- `TestD20SharedCompareBigIntPrecisionRepro`：bigint & 高精度小数 compare==0（复现精度丢失）。
- `TestD20SharedCompareNormalOk`：`-0.001<0`、`2<10` 正确（问题限大数/高精度）。

## Codex 最小复现 + 建议（共有 `internal/core/result`）

- 复现：`go test ./cmd/opstool/ -run TestD20SharedCompareBigIntPrecisionRepro -v`（日志见 checks）。
- 根因：`parseNumeric` 用 `strconv.ParseFloat(...,64)`；`CompareCells` 依此比较。
- 建议最小改动：数值比较改用**精确十进制**比较——如 `math/big.Rat`/`big.Float` 或 `apd` 解析 `a.Text`/`b.Text`（类型为 numeric/int 时），避免 float64 精度丢失；保留 NULL 最小、可解析回退文本的现有口径。这是共享 result 服务，交 Codex 裁决与实现。

## 保留 / 引用前序 + 本轮新增

- 显示沿用 v16 D4 的 `formatNumber`（字符串千分位、保精度）。**本轮新增**：把"显示精确 vs 排序精度丢失"做成对照，并定位到共有 `CompareCells/parseNumeric` 真实缺陷，给 Codex 最小复现。

## 预期 vs 实际

- 预期：受控回环返回相邻大整数/高精度小数/极小负数，核对网格升降序和原值；旧排序规则问题交共有 result 服务 Codex 裁决（只提最小复现）。
- 实际：显示精确（PASS）；共有比较精度丢失**已复现并最小化**（交 Codex）；普通/负数正确。达 PASS（缺陷定位交共有服务）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD20NumberDisplayExact|TestD20SharedCompareBigIntPrecisionRepro|TestD20SharedCompareNormalOk' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v20_a11y_numsort_windows_test.go`（3 用例）。无共有/产品源码改动（共有缺陷交 Codex）。
