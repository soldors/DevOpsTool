# C18 · 日期与时间列透传

Status: PASS
Evidence: LOOPBACK|checks/c18-before-amd64.log.b64
Evidence: LOOPBACK|checks/c18-loopback-amd64.log.b64
Evidence: LOCAL|checks/c18-loopback-exits.txt

## 修复与验收

修前 PG16 微秒 `23:59:59.123456` 被格式化为 `.123`。`internal/adapters/postgres/adapter.go:194` 将无时区时间格式改为 9 位可选小数，保留微秒/纳秒；timestamptz 仍为 UTC RFC3339，date 仍为无时区午夜文本。跨午夜、时差、补零微秒与 date 均通过 result 实际时刻/日期比较。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^TestNight30TypesLive$/^C18$' -count=1 -v
# 修前 1（精度丢失）；修后 0
```

环境：Windows amd64、Go 1.26.1、隔离 PG16.3；原始日志 Base64。
