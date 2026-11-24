# C9 · PG16 日期、时间和数值到视图及 CSV

Status: PARTIAL
Evidence: LOOPBACK|checks/c9-loopback-summary.txt
Evidence: LOOPBACK|checks/c9-loopback-amd64.log.b64
Evidence: LOOPBACK|checks/c9-loopback.csv.b64
Evidence: BUILD|checks/c9-package-amd64.log
Evidence: BUILD|checks/c9-package-386.log
Evidence: BUILD|checks/c9-vet-live-amd64.log
Evidence: LOCAL|checks/c9-env.txt

## 已验证范围

隔离 PostgreSQL 16.3 回环实例中，`TestDay27C9PostgresTypesToViewCSV` 通过正常适配器 `RunQuery` 与导出服务验证：

- 列类型实际为 `int8,numeric,timestamptz,timestamp,date,text`。
- BIGINT 与 NUMERIC 原值保持：`2`、`0.10000000000000001`。
- `timestamp` 小数秒规范化为 `.1`，`date` 按既有适配器格式输出 `YYYY-MM-DD 00:00:00`。
- amount/ts/local_ts/day 的 NULL 均映射为 `Value=nil/Text=""`。
- 当前快照下按时间、数值排序得到 `null,same,precise,base`。

## 阻塞缺陷：timestamptz 丢失时区

同一实际时刻插入为 `2024-01-01T00:30:00+01:00`、`2023-12-31T23:30:00Z`、`2024-01-01T07:30:00+08:00`。数据库 UTC 原值为 `2023-12-31 23:30:00+00`，适配器快照文本却为 `2024-01-01 07:30:00`，偏移量被丢弃。

后果：

- 快照文本被 result 层按无时区时间解析，实际时刻偏移 8 小时；
- `Filter(ts Eq 2023-12-31T23:30:00Z)` 返回空，而应返回 `same,precise,base`；
- 实际 CSV 只有表头，未包含筛选后的三行。

原始对照见 `checks/c9-loopback-summary.txt`，完整失败日志与 CSV 字节分别见 `.log.b64`、`.csv.b64`。

## 跨线最小建议（未实施）

问题位于 `internal/adapters/postgres/adapter.go` 的 `cellFrom(time.Time, typeName)`，不属于 Core 所有权。建议仅对 `timestamptz` 输出带时区的 RFC3339 UTC 文本，`timestamp/date` 保持现有无时区格式：

```go
case time.Time:
    if typeName == "timestamptz" {
        return core.Cell{Value: value, Text: value.UTC().Format(time.RFC3339Nano)}
    }
    return core.Cell{Value: value, Text: value.Format("2006-01-02 15:04:05.999999999")}
```

该最小 diff 可让 result 层现有 C4 时间总序正确恢复实际时刻，不需要改公共接口或 CSV 服务。Codex 修复后应将本 live 测试从失败改为通过，并复跑 CSV 三行期望。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 OPSTOOL_C9_EVIDENCE_DIR=<repo>/reports/core/day-v27/C9/checks go test -tags live ./internal/core/result -run '^TestDay27C9' -count=1 -v   # 1：预期暴露适配器时区缺陷
go test ./internal/core/result -count=1   # amd64/386: 0（live 标签不参与）
go vet -tags live ./internal/core/result   # 0
```

环境：Windows、Go 1.26.1；amd64/386；回环 PG 16.3。PostgreSQL 子进程日志为 GBK/CRLF，已保存 Base64 原始字节。

## Codex 联调清单

- 按上述最小 diff 修复 `timestamptz` 文本映射，然后复跑 `TestDay27C9PostgresTypesToViewCSV`。
- 确认 `timestamp without time zone` 与 `date` 不被误加时区。
- 本项未修改适配器、窗口或 SQL 执行权限。
