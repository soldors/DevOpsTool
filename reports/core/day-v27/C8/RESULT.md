# C8 · CSV 输出的独立字节校验

Status: PASS
Evidence: BUILD|checks/c8-tests-amd64.log
Evidence: BUILD|checks/c8-tests-386.log
Evidence: INJECT|checks/c8-duplicate.csv.b64
Evidence: INJECT|checks/c8-empty-columns.csv.b64
Evidence: INJECT|checks/c8-empty-header.csv.b64
Evidence: INJECT|checks/c8-empty-bom.csv.b64
Evidence: INJECT|checks/c8-truncated.csv.b64
Evidence: INJECT|checks/c8-unicode.csv.b64
Evidence: INJECT|checks/c8-formula.csv.b64
Evidence: BUILD|checks/c8-stress-amd64.log
Evidence: BUILD|checks/c8-package-amd64.log
Evidence: BUILD|checks/c8-package-386.log
Evidence: BUILD|checks/c8-vet-amd64.log
Evidence: LOCAL|checks/c8-env.txt

## 结论

C8 为独立读回验收项，未发现生产缺陷，本项只新增测试。所有代表文件以 Base64 保存真实字节，避免 Git 行尾检查改写。

## 覆盖

`internal/core/export/byte_interop_test.go` 使用 Go 标准库 `encoding/csv.Reader`，并通过正常 `StartSync` 入口导出：

- 重复列投影 `[1,0,1]`：表头与值按指定顺序重复。
- 显式空列投影：原始字节为 BOM + 三条 CRLF（表头 + 2 数据行），Outcome.RowsWritten=2、Bytes=9。
- 空数据带表头：仅 BOM + 表头；空数据不带表头：仅 3 字节 BOM。
- 截断预览：快照 `ReadRows=10001/Truncated=true`、实际 10,000 行，CSV 恰好 10,000 数据行 + 表头，首尾行与字节计数一致。
- Unicode、逗号、引号、字段内 CRLF、NULL 与空串：NULL/空串仍都读回空字段。
- 公式保护：`=`, `+`, `@`, Tab 前加单引号；负整数与超范围负科学计数法保持原值。

## 空列投影的互操作边界

Go `encoding/csv.Reader` 会跳过空行，因此无法把“零字段记录”读回为 `[][]string{{},{}}`。这是既有显式空列契约与标准读取器行为的边界，不是序列化错误：测试用原始 CRLF 条数验证 3 条记录，用 Outcome 验证 2 个数据行和 9 字节，不把空列改成单空字段而破坏既有契约。

## 命令与退出码

```text
OPSTOOL_C8_EVIDENCE_DIR=<repo>/reports/core/day-v27/C8/checks go test ./internal/core/export -run '^TestDay27C8' -count=1 -v   # amd64: 0
GOARCH=386 go test ./internal/core/export -run '^TestDay27C8' -count=1 -v   # 0
go test ./internal/core/export -run '^TestDay27C8' -count=50   # 0
go test ./internal/core/export -count=1   # amd64/386: 0
go vet ./internal/core/export   # 0
```

环境：Windows、Go 1.26.1；amd64 与 386。

## Codex 联调清单

- 前台不要用显示行数反推 Outcome.RowsWritten；导出以请求 Order 和快照实际行数为准。
- 若未来要求零字段 CSV 可被通用读取器回读，需要另定格式契约，不能静默改成单空字段。
