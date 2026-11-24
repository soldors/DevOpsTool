# D3 · PostgreSQL 回环真库目录联验 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/D3-loopback-catalog.log
Evidence: INJECT|checks/D3-ui-identity.log

## 结论

- **真库回环（LOOPBACK）**：复用现有嵌入式 PG16 夹具（`internal/adapters/postgres/loopback_live_test.go`，临时数据目录 + 本地端口），跑 `TestLiveLoopbackCatalogPaging` PASS（10.23s）+ `TestLiveLoopbackPing` PASS（9.24s）——经真实目录服务读取 relations 分页/越界，证明目录服务真实可达。
- **UI 身份/作用域校验（INJECT，复核 day-v25 已合入逻辑）**：产品 `ec1a6e0` 的 `catalogAction` 已实现稳定身份校验（`a.a==browse`、`a.catalog==当前行作用域{session,kind,db,schema}`、名称仍在当前结果、匹配 sidebarFilter）。逐项复核：
  - **同范围重排**：旧行号错位、名称仍存在 → 按名称打开正确对象（`TestD26CatalogReorderByIdentity`）。
  - **旧页/筛选移除**：名称不在当前结果 → **no-op**（`TestD26CatalogStaleOldPageNoop`、`TestD26CatalogFilteredStaleNoop`）。
  - **跨 Schema 同名**：正确作用域(sales)打开本层 orders；伪造别层作用域 **no-op**（不串同名）（`TestD26CatalogCrossSchemaSameName`）。
  - 执行目标 assetID/RunID 全程保持。
- **最小加固**：`requestLiveCatalog` 加 `d.live==nil` 早返回（Demo/离线无目录请求，防空引用；生产恒有 live，无行为变化）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；**嵌入式 PostgreSQL 16**（回环本地端口/临时数据目录，合成数据）；默认 GDI。

## 已验

- LOOPBACK `checks/D3-loopback-catalog.log`：`TestLiveLoopbackCatalogPaging` PASS(10.23s)、`TestLiveLoopbackPing` PASS(9.24s)。
- INJECT `checks/D3-ui-identity.log`（4 PASS）：reorder 身份、旧页 no-op、跨 Schema 作用域、筛选 no-op。

## 修复前后 / 边界

- UI 身份校验：产品已正确（day-v25 合入）；本轮真库 + 多 schema/同名/旧页/筛选复核通过，未发现 UI 缺陷。Core 目录服务查询自身无缺陷（真库分页 PASS）。
- 若 Core 目录服务后续变更，身份口径仍以 `catalogRowScope` + 名称成员为准。

## 参考（DevTools R01 资源树）

- 参考 R01 资源树枚举/刷新/身份；采纳：按 session/资产/层级/库/schema 作用域 + 名称成员校验，跨层同名不串、过期失效。实际采用点：`cmd/opstool/live_catalog_windows.go` `catalogAction`/`catalogRowScope`。

## 命令与退出码

```
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres/ -run 'TestLiveLoopbackCatalogPaging|TestLiveLoopbackPing' -count=1 -v   # 0，2 PASS
go test ./cmd/opstool/ -run 'TestD26CatalogReorderByIdentity|TestD26CatalogStaleOldPageNoop|TestD26CatalogCrossSchemaSameName|TestD26CatalogFilteredStaleNoop' -v   # 0，4 PASS
go vet ./cmd/opstool/   # 0
```

## 源码改动（本线所有权）

- `cmd/opstool/live_catalog_windows.go`：`requestLiveCatalog` 加 `d.live==nil` 早返回（最小加固）。
- 新增 `cmd/opstool/ui_v26_sql_catalog_loopback_windows_test.go`（4 用例）。
