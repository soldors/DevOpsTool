# C9 · PostgreSQL 标识符与 dollar quote

Status: PASS
Evidence: LOOPBACK|checks/c9-loopback-summary.txt
Evidence: LOOPBACK|checks/c9-loopback-amd64.log.b64
Evidence: BUILD|checks/c9-tests-amd64.log
Evidence: BUILD|checks/c9-tests-386.log
Evidence: LOCAL|checks/c9-exits.txt

## 验收

新增 `internal/core/sqltext/night30_boundary_test.go` 的 C9 用例，并复用 PG16 `TestDay27C3PostgresDialectLoopback`。

- 中文、组合字符 `é`、补充平面 `😀` dollar tag；连续美元符标识符 `foo$$bar$`；中文标识符相邻 `$`。
- 相似但不同的 tag 保持大小写敏感；全角 `＄` 不当作分隔符。
- 每条语句的开始、结束、内部 semicolon 均用 `Locate` 核对 canonical Statement；所有区间回切原 UTF-8 字节。
- PG16 实际解析确认值、列名和内部 semicolon 不误切；位置参数仍分成独立语句。

## 命令与退出码

```text
go test ./internal/core/sqltext -run '^(TestNight30C9|TestDay27C3)' -count=1 -v       # amd64/386: 0
OPSTOOL_PG_LIVE=1 OPSTOOL_C3_EVIDENCE_DIR=<repo>/reports/core/night-v30/C9/checks go test -tags live ./internal/core/sqltext -run '^TestDay27C3PostgresDialectLoopback$' -count=1 -v
# 0
```

环境：Windows amd64、Go 1.26.1、隔离 PostgreSQL 16.3；386 仅执行单元/边界测试。原始 PG 日志 GBK/CRLF，以 Base64 保存。生产代码未改。
