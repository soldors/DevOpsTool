# C46 · 目录中列的排序

Status: PASS
Evidence: LOOPBACK|checks/c46-loopback-amd64.log.b64
Evidence: LOCAL|checks/c46-loopback-exits.txt

## 验收

复用 C16 隔离夹具：零列表返回 0 列/Total 0；视图列 ordinal 为 1/2；表、视图、零列表关系类型不串；跨 schema 同名 `Name` 列归属保留。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^TestNight30CatalogLive$/^C46$' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1、隔离 PG16.3；原始日志 Base64。
