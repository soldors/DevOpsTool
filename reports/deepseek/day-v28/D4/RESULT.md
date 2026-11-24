# D4 · 真实 PG16 到 SQL 对象树 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/D4-loopback.log
Evidence: INJECT|checks/D4-ui-chain.log

## 结论

- **真库回环（LOOPBACK）**：复用现有嵌入式 PG16 夹具临时数据目录/本地端口，`TestLiveLoopbackCatalogPaging` PASS(8.60s) + `TestLiveLoopbackPing` PASS(8.84s)——真实目录服务 relations 分页/越界可达。
- **UI 身份链路（INJECT，产品 5bdd45c catalogAction 身份/作用域校验）**：
  - 换页/旧页：名称不在当前结果 → 旧动作 **no-op**。
  - 切 Schema：`a.catalog.schema` 与当前作用域不符 → **no-op**（不串别层同名）。
  - 同层同范围按名称打开正确对象；执行目标 assetID/RunID 不漂移。
  - 对象详情回焦由 interaction inspector-close（day-v24/v26 合入）保证，本项未改。
- 结论：真实目录服务 + UI 身份校验链路正确；无产品缺陷（本线未改 Core 目录服务）。真库结果与 UI 注入分层登记（LOOPBACK / INJECT）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 PostgreSQL 16 回环（合成数据）；默认 GDI。

## 已验

- LOOPBACK `checks/D4-loopback.log`：`TestLiveLoopbackCatalogPaging`(8.60s)、`TestLiveLoopbackPing`(8.84s) PASS。
- INJECT `checks/D4-ui-chain.log`（3 PASS）：旧页 no-op、跨 Schema 作用域 no-op、同范围打开。

## 分层

- 真库层（目录服务 relations 分页）：LOOPBACK PASS。
- UI 层（身份/作用域/回焦）：INJECT PASS（复用产品校验）。

## 参考（R01 目录树）

- 参考 R01 目录枚举/分页；采纳：按会话/资产/层级/库/schema 作用域 + 名称成员校验，旧页/跨层失效。实际采用点：`cmd/opstool/live_catalog_windows.go catalogAction/catalogRowScope`（产品既有）。

## 命令与退出码

```
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres/ -run 'TestLiveLoopbackCatalogPaging|TestLiveLoopbackPing' -count=1 -v   # 0，2 PASS
go test ./cmd/opstool/ -run 'TestD28CatalogOldPageNoop|TestD28CatalogCrossSchemaScopeNoop|TestD28CatalogSameScopeOpens' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（目录身份校验已正确；Core 目录服务未改）。新增 `cmd/opstool/ui_v28_sql_catalog_chain_windows_test.go`（3 用例）。
