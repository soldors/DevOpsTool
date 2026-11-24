# C47 · 特殊名称和 CSV

Status: PASS
Evidence: LOOPBACK|checks/c47-loopback-amd64.log.b64
Evidence: LOCAL|checks/c47-loopback-exits.txt

## 验收

PG16 合法列名含换行、双引号、逗号，经正常 RunQuery 和 CSV 导出后用独立 reader 读回，字段映射、表头与值完全一致；嵌入换行/引号按 RFC4180 编码。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^TestNight30CatalogLive$/^C47$' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1、隔离 PG16.3；原始日志 Base64。
