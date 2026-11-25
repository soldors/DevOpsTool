# C3399 性能与证据索引

## 可复跑入口

- 身份与旧契约：`go test -json -count=1 ./internal/core/browse -run '^(TestV33C3351SchemaIdentityAcrossDatabases|TestIdentityKeysAreStableAndLengthSafe|TestPagingPassthrough)$'`
- PG16 权限：`OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -json -count=1 -tags live ./internal/adapters/postgres -run '^TestV33C3366Permissions$'`
- 双版本：`OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -json -count=1 -tags live ./internal/adapters/postgres -run '^TestV33C3386CrossVersion$'`
- 资源：`OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -json -count=1 -tags live ./internal/adapters/postgres -run '^TestV33C3391Resources$'`
- 千对象单页复验：`OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -json -count=1 -tags live ./internal/adapters/postgres -run '^TestV33C3391Resources$/^C3392$'`

## 本机实测

| 场景 | 行数 | 耗时 | 分配字节 | 连接峰值/残留 |
| --- | ---: | ---: | ---: | ---: |
| 小库基线 | 2 | 22.4888ms | 99,240 | 0 / 0 |
| 千对象单页 | 1,000 | 27.6574ms | 378,136 | 0 / 0 |
| 十页拼接 | 1,000 | 259.3024ms | 1,355,896 | 0 / 0 |
| 八请求并发 | 8×100 | 39.7298ms | 1,546,928 | 7 / 0 |
| 释放后复跑 | 1,000 | 140.2597ms | 381,192 | 0 / 0 |

数据来自 `checks/C3391-C3395-resources.jsonl` 与 `checks/C3399-resource-rerun.jsonl`。这是 Windows amd64、Go 1.26.1、本机隔离 PG16.3 的单次可比样本，不构成跨机器性能承诺。

## 证据分组

- C3351–C3355：`checks/C3351-C3355-identity.jsonl`
- C3356–C3360：`checks/C3356-C3360-paging.jsonl`
- C3361–C3365：`checks/C3361-C3364-before.jsonl`、`checks/C3361-C3365-generation.jsonl`、`checks/C3361-C3365-browse-regression.jsonl`
- C3366–C3370：`checks/C3366-C3370-permissions.jsonl`
- C3371–C3375：`checks/C3371-C3375-core-refresh.jsonl`、`checks/C3372-ui-refresh.jsonl`
- C3376–C3380：`checks/C3376-C3379-health-live.jsonl`、`checks/C3377-C3380-health-core.jsonl`
- C3381–C3385：`checks/C3381-C3385-fields.jsonl`
- C3386–C3390：`checks/C3386-C3390-cross-version.jsonl`
- C3391–C3395：`checks/C3391-C3395-resources.jsonl`
- C3396–C3399：`checks/C3396-C3398-handoff.jsonl`、`checks/C3399-resource-rerun.jsonl`

## 实现锚点

- 目录层级范围：`internal/core/browse/browse.go:62`、`internal/core/browse/browse.go:113`
- 代次与取消：`internal/core/browse/browse.go:128`、`internal/core/browse/browse.go:190`、`internal/core/browse/browse.go:289`
- 稳定身份：`internal/core/browse/browse.go:248`、`internal/core/browse/browse.go:275`
- PostgreSQL 分页与权限：`internal/adapters/postgres/catalog.go:52`、`internal/adapters/postgres/catalog.go:67`、`internal/adapters/postgres/catalog.go:105`、`internal/adapters/postgres/catalog.go:146`、`internal/adapters/postgres/catalog.go:206`
- 双版本夹具：`internal/adapters/postgres/v33_catalog_live_test.go:42`、`internal/adapters/postgres/v33_catalog_live_test.go:390`
- 资源测量：`internal/adapters/postgres/v33_resources_live_test.go:25`、`internal/adapters/postgres/v33_resources_live_test.go:55`
