# D20 · SQL 正常入口串联验收 · RESULT

Status: PASS

Evidence: INJECT|checks/D20-e2e.log
Evidence: LOOPBACK|(见 D4)checks/../D4/checks/D4-loopback.log

## 结论

- **端到端串联**（合成查询，INJECT 受控适配器 + CSV 读回）`TestD28SQLEndToEnd` PASS：
  1. 对象浏览（`browseAsset analytics-prod`）**不改执行目标**（assetID 保持 orders-prod）。
  2. 执行（F5/`runCurrent`，demo 成功）：`runningSession=会话`、**RunID 归属**。
  3. 宽表结果（id/name，含 NULL）→ 筛选「甲」→ 可见 1 行。
  4. 详情：按 **resultRow 身份命中**（快照+会话+sourceIndex）打开 inspector、选中保持。
  5. 复制：清筛选后按可见顺序取原值（含「订单甲」）注入剪贴板。
  6. CSV 导出（注入选择器）→ **读回文件含「订单甲」**。
  7. 第二会话隔离（各自 selected）。
- 全文记录/执行目标/RunID 一致；真实库分页回投见 D4 LOOPBACK（`TestLiveLoopbackCatalogPaging` PASS），执行服务归 Core（未改）。
- 各路径证据层级：真实库目录=LOOPBACK(D4)；UI 串联=INJECT(本项)；真实前台另存为=D5 PARTIAL / D19 驱动。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；mock 执行 + 注入剪贴板/选择器 + 临时目录；默认 GDI。

## 已验（INJECT，`checks/D20-e2e.log`，1 PASS）

- 七步串联全通过（browse≠target、RunID、filter、detail 身份、copy、CSV 读回、双会话）。

## 分层证据

- 真库目录/分页：LOOPBACK（D4）。UI 串联：INJECT（本项）。执行服务真实结果：Core（D4 真库/D15 只读）。

## 参考（R01/R03/R05 全链路）

- 参考目录/行/结果/导出全链路；采纳：浏览≠执行目标、身份化行打开、原值复制、快照导出、会话隔离。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28SQLEndToEnd' -v   # 0，PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCatalogPaging -v   # D4 LOOPBACK PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（串联正确；执行/导出入口归 Core，未改）。新增 `cmd/opstool/ui_v28_sql_e2e_windows_test.go`（1 用例）。
