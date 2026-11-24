# C14 · 参数与类型元数据

Status: PASS
Evidence: LOOPBACK|checks/c14-loopback-amd64.log.b64
Evidence: LOCAL|checks/c14-exits.txt

## 验收

复用隔离 PG16 夹具，通过 pgx `Prepare` 执行合成 prepared query，并把同一行经正常适配器字面量查询逐单元对照：

- `$1..$4` 参数不误作 dollar quote，分词得到两条独立语句。
- 列类型为 `int8,numeric,timestamptz,text`。
- BIGINT `9007199254740993`、NUMERIC `0.10000000000000001`、UTC RFC3339 时间文本与 NULL 均保持。
- prepared 与字面量路径的 `core.Cell` 完全一致。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^TestNight30Live$/^C14$' -count=1 -v
# 0
```

环境：Windows amd64、Go 1.26.1、隔离 PostgreSQL 16.3；参数值和凭据均为合成。原始日志为 Base64。
