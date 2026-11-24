# C19 · PostgreSQL 类型缺省策略

Status: PASS
Evidence: LOOPBACK|checks/c19-loopback-amd64.log.b64
Evidence: BUILD|checks/c19-unit-amd64.log
Evidence: LOCAL|checks/c19-loopback-exits.txt
Evidence: LOCAL|checks/c19-unit-exits.txt

## 验收

PG16 enum、enum array、jsonb、numeric 经正常适配器返回可读文本和真实元数据；自定义类型不被猜成数值/时间。未知 OID 单元夹具返回空 TypeName 与无时区文本，按普通文本比较，不猜类型。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^TestNight30TypesLive$/^C19$' -count=1 -v # 0
go test ./internal/adapters/postgres -run '^TestNight30C19Unknown' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1、隔离 PG16.3；jsonb 当前契约文本为 `map[a:1]`。
