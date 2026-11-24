# C3 · PostgreSQL 方言下分词的字节边界

Status: PASS
Evidence: INJECT|checks/c3-before-amd64.log
Evidence: BUILD|checks/c3-after-amd64.log
Evidence: LOOPBACK|checks/c3-loopback-summary.txt
Evidence: LOOPBACK|checks/c3-loopback-amd64.log.b64
Evidence: BUILD|checks/c3-package-amd64.log
Evidence: BUILD|checks/c3-package-386.log
Evidence: BUILD|checks/c3-stress-amd64.log
Evidence: BUILD|checks/c3-vet-amd64.log
Evidence: BUILD|checks/c3-vet-live-amd64.log
Evidence: LOCAL|checks/c3-env.txt

## 缺陷与修复

修前两类缺陷：

- `$标签$半;分号$标签$` 被拆成 `SELECT $标签$半`、`分号$标签$` 两条，光标落在分号前会定位到错误语句。
- `SELECT 1 AS foo$bar$; SELECT 2;` 被整段吞成一条，因为扫描器把标识符内部的 `$bar$` 错当 dollar quote 起点。

`internal/core/sqltext/sqltext.go` 的 `dollarTagLen` 改为按 UTF-8 rune 识别 PostgreSQL 标识符 tag：

- tag 可为空或 Unicode 字母/下划线开头，后续为 Unicode 字母/数字/下划线；
- `$1$` 仍不是 dollar quote；
- `$` 前一 rune 属于标识符时拒绝作为 tag 起点，因此 `foo$bar$`、`表$名$` 保持为标识符；
- 返回长度仍是字节长度，`skipDollar` 与 Statement.Start/End 继续对应原脚本字节。

`escapeEnabled` 同步改为识别 Unicode 标识符边界，避免中文标识符后的 `E` 被误认为转义字符串前缀。

## PG16 回环确认

新增 `//go:build live` 的 `TestDay27C3PostgresDialectLoopback`，直接连接隔离 PostgreSQL 16，不经 OpsTool 适配器：

- `$标签$半;分号$标签$` 返回 `半;分号`，列名 `value`；
- `foo$bar$` 与 `表$名$` 均被 PG 接受为列名；
- `E'a\'b;c'` 返回 `a'b;c`；
- 嵌套块注释中的分号不拆；
- 上述脚本追加 `; SELECT 2;` 后 `SplitAll` 均恰好两条，区间有序且 `script[Start:End] == Text`；
- `SELECT $1; SELECT $2;` 保持两条位置参数语句。

结果见 `checks/c3-loopback-summary.txt`。PostgreSQL 子进程日志为 GBK/CRLF，原始字节以 `.log.b64` 保存。

## 单元验证

`dialect_boundary_test.go` 覆盖 Unicode tag、ASCII/Unicode 标识符相邻美元符号、位置参数、E 字符串、嵌套注释、多条 SQL，以及 Unicode tag 内光标的 `Locate`。修前失败见 `checks/c3-before-amd64.log`。

## 命令与退出码

```text
go test ./internal/core/sqltext -run '^TestDay27C3' -count=1 -v   # 修前 amd64: 1
go test ./internal/core/sqltext -run '^TestDay27C3' -count=1 -v   # 修后 amd64: 0
OPSTOOL_PG_LIVE=1 OPSTOOL_C3_EVIDENCE_DIR=<repo>/reports/core/day-v27/C3/checks go test -tags live ./internal/core/sqltext -run '^TestDay27C3PostgresDialectLoopback$' -count=1 -v   # 0
go test ./internal/core/sqltext -count=1 -v   # amd64/386: 0
go test ./internal/core/sqltext -run '^TestDay27C3' -count=100   # 0
go vet ./internal/core/sqltext   # 0
go vet -tags live ./internal/core/sqltext   # 0
```

环境：Windows、Go 1.26.1；amd64/386；回环 PG 16.3。

## DevTools 参考

参考 `8970b93` 的 `internal/modules/sql_query/script_exec.go`：`splitSQLStatementSpansDialect`（`:230`）按方言维护 dollarTag 并保存字节区间；`executionSQLScript`（`:116`）冻结选区；`byteOffsetOfRune`（`:94`）与 `lineColumnAt`（`:79`）区分字节/rune 偏移。C3 沿用“扫描状态 + 原脚本字节区间”原则，未引入 DevTools 依赖。

## Codex 联调清单

- 未改 SQL 执行权限、适配器或前台；`SplitAll/Locate` 公共签名不变。
- U& 转义串与 psql 反斜杠命令仍按包契约不支持，不在此次扩展。
