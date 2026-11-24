# D14 · 资源树刷新与详情失效 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/D14-loopback.log
Evidence: INJECT|checks/D14-ui.log

## 结论

- **真库回环（LOOPBACK）**：`TestLiveLoopbackCatalogPaging`(9.34s) PASS——真实目录 relations 分页可达。
- **UI 身份/作用域（INJECT，产品 f210da4 已实现 catalogRowScope 校验）**：
  - **分页/重排同名**：按名称打开正确对象、执行目标/RunID 不漂移（`TestN30CatalogRefreshIdentity`）。
  - **旧页/对象消失**：名称不在当前结果 → no-op（`TestN30CatalogOldPageNoop`）。
  - **schema 切换**：`a.catalog.schema` 与当前作用域不符 → no-op（`TestN30CatalogSchemaSwitchNoop`）。
- 结论：刷新/重排/切 Schema/对象消失下旧命中失效、执行目标保持——UI 正确；真实回环分页 PASS；Core 目录服务归 Core（未改）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 PG16 回环 + 合成 browse 结果。

## 已验

- LOOPBACK `checks/D14-loopback.log`（分页 PASS）。
- INJECT `checks/D14-ui.log`（3 PASS）：身份重排、旧页 no-op、schema no-op。

## 分层

- 真库分页：LOOPBACK。UI 身份：INJECT。Core 目录服务：Core。

## 参考（R01 资源树）

- 参考 R01 资源树刷新/身份；采纳：作用域+名称成员、旧页/跨层失效。

## 命令与退出码

```
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCatalogPaging -v   # 0，PASS
go test ./cmd/opstool/ -run 'TestN30CatalogRefreshIdentity|TestN30CatalogOldPageNoop|TestN30CatalogSchemaSwitchNoop' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（UI 正确；Core 未改）。新增 `cmd/opstool/ui_night30_sql_catalog_refresh_windows_test.go`（3 用例）。
