# C16 · PostgreSQL 元数据名称边界

Status: PASS
Evidence: LOOPBACK|checks/c16-loopback-amd64.log.b64
Evidence: BUILD|checks/c16-vet-live.log
Evidence: LOCAL|checks/c16-loopback-exits.txt

## 验收

新增 `night30_catalog_live_test.go`：隔离 PG16 创建大小写/中文引号 schema、跨 schema 同名表、视图和特殊列。验证 Schemas/Relations/Columns 精确保留名称、schema 归属、列序与表类型；`current_schema()` 为 public。所有查询走正常目录适配器。

## 命令与退出码

```text
go vet -tags live ./internal/adapters/postgres # 0
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^TestNight30CatalogLive$/^C16$' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1、隔离 PG16.3、合成对象；原始日志 Base64。
