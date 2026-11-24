# C10 · CSV 文本互操作

Status: PASS
Evidence: INJECT|checks/c10-before-amd64.log
Evidence: INJECT|checks/c10-after-amd64.log
Evidence: INJECT|checks/c10-before-failure.csv.b64
Evidence: INJECT|checks/c10-interop.csv.b64
Evidence: INJECT|checks/c10-readback.txt
Evidence: INJECT|checks/c10-regression-amd64.log
Evidence: INJECT|checks/c10-regression-386.log
Evidence: INJECT|checks/c10-package-amd64.log
Evidence: INJECT|checks/c10-package-386.log
Evidence: BUILD|checks/c10-vet-amd64.log

## 独立读回

`internal/core/export/interop_test.go:17` 通过正常 `StartSync` 入口写文件，再使用 Go 标准库 `encoding/csv.Reader` 独立解析，覆盖：

- UTF-8 BOM、中文表头与值；
- 逗号、双引号转义、表头内逗号/引号/换行；
- 记录间 CRLF，以及字段内 CRLF、裸 LF、裸 CR；
- `=`, `+`, `@`, Tab、CR、LF、前导空格触发的公式防护；
- 负整数、高精度负小数、负科学计数法；
- NULL 与空串都写为空字段，字面量 `NULL` 仍写为 `NULL`。

原始 CSV 以 Base64 保存，避免 Git 行尾检查改写。`encoding/csv.Reader` 按自身规则把字段内 CRLF 规范化为 LF；测试另断言原始字节中的 `"first\r\nsecond"` 和 `"bare\nnewline"` 均存在，因此该规范化不是导出缺陷。

## 修复的序列化错误

修复前 `-1e1000` 与 ` -1e1000` 被 `formulaGuard` 加上单引号，独立读回变为 `'-1e1000`。原因是 `strconv.ParseFloat` 对超出 float64 范围的合法十进制返回范围错误，公式防护据此误判为文本。修复前原始字节见 `checks/c10-before-failure.csv.b64`，失败日志见 `checks/c10-before-amd64.log`。

`internal/core/export/export.go:381` 保留 ParseFloat 快速路径；仅在它报错时，用 `isDecimalNumber`（`:400`）做无分配的十进制语法检查。合法负数十进制/科学计数法保持原值，`-1/2`、`-abc`、`-1e` 等仍加单引号。未用 big.Rat 回退，避免超长指数触发大数分配。

## 命令与退出码

```text
OPSTOOL_C10_EVIDENCE_DIR=<repo>/reports/core/day-v20/C10/checks go test ./internal/core/export -run '^TestC10' -count=1 -v   # amd64: 0
go test ./internal/core/export -run '^(TestC4|TestC5|TestC9|TestC10)' -count=1 -v   # 0
GOARCH=386 go test ./internal/core/export -run '^(TestC4|TestC5|TestC9|TestC10)' -count=1 -v   # 0
go test ./internal/core/export -count=1   # amd64: 0
GOARCH=386 go test ./internal/core/export -count=1   # 0
go vet ./internal/core/export   # 0
```

## Codex 联调清单

- 修复位于直属 export Go 文件，未改公共接口、快照或前台交互。
- CSV 既有表达中 NULL 与空串不可区分；若业务要求保留 NULL 语义，需要另定带标记格式或旁路元数据，不能静默改变当前 CSV。
- 表格软件对超长负数的显示/精度由其自身决定；OpsTool 现在保证文件字节不再插入公式防护前缀。
