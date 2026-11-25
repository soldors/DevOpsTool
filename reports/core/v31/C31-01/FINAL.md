# C31-01 FINAL · PostgreSQL 目录、连接与分页契约

## 结论

- 轮次：C3101–C3150，50/50 PASS，0 PARTIAL，0 BLOCKED。
- 真库：本机隔离 PostgreSQL 15.3（`server_version_num=150003`）与 16.3（`160003`），均绑定 `127.0.0.1` 临时端口。
- 交付：可复跑双版本目录夹具、分页与权限契约、稳定对象身份键、取消/重试与跨版本对照。
- 未改公共 `internal/core/contracts.go`、UI、依赖或构建配置。

## 实际修复

1. **分页归一**：`internal/adapters/postgres/catalog.go:52` 保留默认 200、负 offset 归零，新增上限 1000；四个目录入口回填生效 `Limit/Offset`。证据：C3111–C3120。
2. **目录权限过滤**：`catalog.go:67`、`:105`、`:146`、`:204` 在 count/list 同步使用 CONNECT、USAGE、SELECT 权限谓词，最小角色不再看到不可访问数据库/schema/relation/column 名称。修前基线重放见 `checks/C3147-baseline.jsonl`，修后见 `checks/C3146-C3147.jsonl`。
3. **稳定对象身份**：`internal/core/browse/browse.go:40` 增加 `ObjectIdentity`，`:189` 为目录结果生成键，`:216` 使用长度前缀避免名称边界碰撞；列键使用 attnum，重名列可区分。证据：C3131–C3140。

## 双版本夹具

- 种子：`internal/adapters/postgres/v31_catalog_live_test.go:31`。
- 启动：`:126` 直接调用本机 `initdb/pg_ctl`，临时根目录前缀 `opstool-v31-pg15-*` / `opstool-v31-pg16-*`。
- 清理：`:244` 先关连接、`pg_ctl stop -m fast`，再删除临时根；C3110 实测两目录均不存在。
- PG15 默认 `C:\Program Files\PostgreSQL\15\bin`；PG16 默认 `.cache/night-v30/c44-integration/pg16-binaries/bin`；可用 `OPSTOOL_V31_PG15` / `OPSTOOL_V31_PG16` 覆盖。
- 入口：`TestV31C31Catalog`、`TestV31C31Paging`、`TestV31C31Connect`、`TestV31C31Columns`、`TestV31C31Final`。

## 验证

- C3148：7 个 Core 包 253 个命名测试/子测试通过；vet 无输出。
- C3149：Windows amd64/386 全程序编译成功。
- amd64 SHA256：`1abeb3dbb2f53f1e60bfd7b48d4b1069aad4a09456ad91628c0d976ae0259377`。
- x86 SHA256：`7d783a7a5cc8ebefedd28aa392a2c099f894c5b8587e4e809df0ea5c92f9e291`。
- 性能记录：1005 对象目录页读 1000 项，PG15 34.3799ms、PG16 31.458ms；仅作本机基线，不作跨机器性能承诺。

## DevTools 参考

- R01：`internal/modules/sql_query/schema_refresh.go` 的 `startNodeRefresh`、`resumeSchemaReexpand`，`schema_paging.go` 的 `trimSchemaPage`；采纳局部刷新与分页截断思路，落到 Browse Generation 与目录分页。
- R03：`internal/ui/components/datagrid_filter.go` 的 `VisibleDataIndices`、`internal/exportio/exportio.go` 的 `WriteAtomic`；本包仅借“原对象与可见页分离”的身份思路，导出原子性留 C31-04。
- R05：`internal/modules/sql_query/query_timeout.go` 的 `beginTabRun`、`releaseTimedOutRun`；采纳任务归属与迟到完成失效，落到 BrowseID/SessionID/Generation。

## 交接

- Codex/UI 线可在不改公共契约的情况下消费 `BrowseResult.Identities[].Key` 作为树节点稳定引用；OID 未暴露到公共结构，跨数据库物理身份仍由 PostgreSQL OID 承担。
- 跨机器复跑需提供 PG15.3/PG16.3 二进制或设置覆盖变量；系统 PostgreSQL 服务不作为夹具。
- 原始证据、基线失败日志、构建日志与 SHA 均在本包 `checks/`；候选在工作树外 `.cache/v31-core-build/C31-01/`。
