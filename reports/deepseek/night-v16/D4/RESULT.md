# D4 · 结果值呈现和长字段详情 · RESULT

Status: PASS

Evidence: INJECT|checks/D4-cell-presentation-tests.log

## 结论

- 走现有 SQL 网格呈现路径（`paint_grid_windows.go`），发现并修复一处**真实数字呈现缺陷**：`formatNumber` 原用 `parseFloat`(float64)+`%.2f` 强补两位小数，导致 DECIMAL/大整数/极小负数精度破坏——
  - `0.123456` → `0.12`（DECIMAL 精度丢失）；
  - `9999999999999999999.5` → `10,000,000,000,000,000,000.00`（float64 溢出到 1e19，数值错误）；
  - `-0.001` → `-0.00`（极小负数被抹零）。
- **最小修复**（本线 `paint_grid_windows.go`）：`formatNumber` 改为**纯字符串**处理——仅对整数部分加千分位、**保留原始小数位**、不 parseFloat、不强补、不四舍五入；非数值文本（时间等）原样返回（`isNumericLiteral` 判定）。修复后四类样本精确呈现，且全量 `go test ./cmd/opstool/` 无回归（原测试未断言旧的丢失精度行为）。
- NULL 与空串按类型语义区分（INJECT 验证）：`cellText` NULL/空均 ""（排序/导出口径统一）；`cellOriginal` NULL 返回 "NULL"+isNull=true、空串返回 ""+false——二者可区分；长字段详情 `cellOriginal/rowOriginal` 返回完整原值不截断。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1。一次性合成数据（内存 resultSnapshot 夹具），无真库/前台依赖。

## 已验（INJECT，`checks/D4-cell-presentation-tests.log`，4 PASS）

- `TestD4NumberPrecisionPreserved`（修复回归）：`0.123456→0.123456`、`123456789012345678→123,456,789,012,345,678`、`9999999999999999999.5→9,999,999,999,999,999,999.5`（精确非 1e19）、`-0.001→-0.001`、`1234.5→1,234.5`、`3.1→3.1`（不再强补 3.10）、时间戳原样。
- `TestD4NullVsEmptyTypeSemantics`：NULL vs 空串 vs 普通文本 的 `cellText`/`cellOriginal` 语义正确。
- `TestD4LongValueDetailFull`：200 个中文字符超长值，`cellOriginal` 与 `rowOriginal` 返回完整原文（不截断）。
- `TestD4HeaderDataConsistency`：`formatNumber` 幂等；时间戳不误当数字（对齐由 `column.typ` 决定，不因文本误判）。

## 保留 / DevTools 适配（R03）

- 参考 DevTools R03。
- 本线落点：`cmd/opstool/paint_grid_windows.go formatNumber`（修复）、`result_cell_windows.go cellText/cellOriginal/isNull/rowOriginal`（NULL/空/长值语义）、`paintGridTable` 数字列右对齐 + `resultValueFont`（_id/_at/数字用等宽）。数字列对齐（表头+数据 `textRight`）与类型字体本就一致。

## 预期 vs 实际

- 预期：窄窗宽表覆盖 DECIMAL/大整数/时间/中文/NULL/空串/超长；数字列对齐、表头数据一致、省略时详情完整且保类型语义。
- 实际：DECIMAL/大整数/极小负数精度缺陷**已修复**；NULL/空/长值详情/类型对齐全部满足。窄窗与浅深视觉和原生截图属前台项（逻辑已覆盖，见未验条件）。

## 命令与退出码

```
go build ./...                                   # exit 0
go test ./cmd/opstool/ -run 'TestD4NumberPrecisionPreserved|TestD4NullVsEmptyTypeSemantics|TestD4LongValueDetailFull|TestD4HeaderDataConsistency' -v   # exit 0，4 PASS
go test ./cmd/opstool/                           # exit 0（全量无回归）
```

## 源码改动（本线所有权内）

- 改 `cmd/opstool/paint_grid_windows.go`（`formatNumber` 字符串精确加千分位 + `isNumericLiteral`）。
- 新增 `cmd/opstool/ui_v16_sql_cellpresent_windows_test.go`（4 用例）。
- 无共享入口改动。

## 未验条件

- 真实前台窄窗宽表视觉与浅深主题截图为前台项；数字呈现逻辑已 INJECT 精确验证。
