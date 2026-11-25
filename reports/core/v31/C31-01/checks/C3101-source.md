# C3101 目录入口与分页字段

## 调用链

- 原生对象树在 `cmd/opstool/live_catalog_windows.go:191-207` 按层级构造 `browse.BrowseRequest`；数据库、schema、关系、列分别设置 `Database`、`Schema`、`Relation`。
- 编排入口为 `internal/core/browse/browse.go:86` 的 `Service.Start`；`internal/core/browse/browse.go:156-164` 将冻结请求分派到 `core.CatalogReader`。
- PostgreSQL 实现为 `internal/adapters/postgres/catalog.go:61`（Databases）、`:97`（Schemas）、`:135`（Relations）、`:188`（Columns）。
- 公共分页结构在 `internal/core/contracts.go:58-62`：`Offset`、`Limit`、返回值 `Total`；`Limit <= 0` 由实现决定默认值。
- PostgreSQL 默认页长在 `internal/adapters/postgres/catalog.go:47-57`：`defaultCatalogPage = 200`，负 offset 归零；当前实现没有最大页长上限。

## 查询与返回字段

| 入口 | 查询/排序 | 返回字段 |
| --- | --- | --- |
| Databases | `pg_database`，`datallowconn`，按 `datname` 排序 | `Name`、`Owner`、`Comment`、`Paging.Total` |
| Schemas | `pg_namespace`，排除临时/toast，按 `nspname` 排序 | `Name`、`Owner`、`Comment`、`Paging.Total` |
| Relations | `pg_class JOIN pg_namespace`，`relkind IN ('r','v','m','p')`，按 `relname` 排序 | `Schema`、`Name`、`Kind`、`Comment`、`Paging.Total` |
| Columns | `pg_attribute JOIN pg_class JOIN pg_namespace`，排除删除列，按 `attnum` 排序 | `Schema`、`Table`、`Name`、`TypeName`、`Nullable`、`Default`、`Position`、`Comment`、`Paging.Total` |

## 本轮运行

`checks/C3101-C3105.jsonl` 中 `TestV31C31Catalog/C3101` 在隔离 PG15.3 与 PG16.3 分别调用四个真实入口，确认返回非空且 `Total >= 1`，分页字段为 `Offset/Limit/Total`。
