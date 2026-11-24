# D6 · CSV 内容互操作与安全转义 · RESULT

Status: PASS

Evidence: INJECT|checks/D6-csv-interop.log
Evidence: LOOPBACK|checks/D6-loopback-csv.log

## 结论

- 合成结果网格（换行、双引号、中文、空值、前导空白、公式防护前缀 `= + - @`）经既有共享 `writeCSV/csvEscape`（**未改共享**）冻结视图导出到临时目录，再用标准 CSV 读取器 `encoding/csv` 逐字段读回：UTF-8 BOM、表头/数据一致、引号与换行往返、前导空白保留、公式防护（前置单引号）、行序一致、SHA256 均已核对 PASS。
- 底层真库 CSV 往返一致性以 LOOPBACK 实测 PASS（`TestLiveLoopbackCSVConsistency`）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；回环 PostgreSQL 16（`OPSTOOL_PG_LIVE=1`）。合成数据。

## 已验（INJECT，`checks/D6-csv-interop.log`）

固定 5 行夹具导出 → 标准读取器读回 6 条（表头+5 行），逐字段：
- `含,逗号`（逗号转义）、`引"号`（双引号 `""` 转义）、`多行\n第二行`（换行引号包裹往返）、`` 空值、` 前导空白`（前导空格保留）。
- 公式防护：`=SUM(A1)`→`'=SUM(A1)`、`+1`→`'+1`、`-2`→`'-2`、`@cmd`→`'@cmd`（防 CSV 公式注入）。
- 编码：文件以 `EF BB BF`(UTF-8 BOM) 起始，`\r\n` 行结束。行序与夹具一致。
- SHA256：`37ac041ea37e20a82a53ed321926b5841bbf10d41bd22f58bc43069d3f72ca85`（同输入确定输出）。

## 真实真库（LOOPBACK，`checks/D6-loopback-csv.log`）

`TestLiveLoopbackCSVConsistency` PASS（7.47s）：真库查询结果导出 CSV 后读回一致。

## 口径 / DevTools 适配（R03）

- 参考 DevTools R03。NULL 与空串：导出 `cellText` 口径 NULL/空均写空字段（排序/导出统一）；详情 `cellOriginal` 区分（见 D4）。
- 本线落点：复用共享 `ops_windows.go writeCSV/csvEscape`（未改）；本测试 `ui_v16_sql_csvinterop_windows_test.go` 用标准库读取器逐字段核对。

## 预期 vs 实际

- 预期：读取合成网格的换行/双引号/中文/空值/前导空白/公式防护，冻结视图导出临时目录，CSV 读取器逐字段检查（SHA256/编码/行序/NULL 规则/公式值）。
- 实际：全部满足（INJECT）；真库往返一致（LOOPBACK）。无缺陷，无共享改动。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD6CSVInteropAndFormulaGuard' -v                                              # exit 0，PASS（sha256 见日志）
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency -v      # exit 0，PASS(7.47s)
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v16_sql_csvinterop_windows_test.go`（1 用例）。无产品源码改动、无共享改动。
