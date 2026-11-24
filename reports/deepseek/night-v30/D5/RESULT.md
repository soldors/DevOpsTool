# D5 · SQL 连接与执行目标 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/D5-loopback.log
Evidence: INJECT|checks/D5-dualtarget.log

## 结论

- **真库只读回环（LOOPBACK）**：嵌入式 PG16 `TestLiveLoopbackCatalogPaging`(11.29s) + `TestLiveLoopbackPing`(9.87s) PASS——只读目标真实可达。
- **UI 绑定/门禁（INJECT）**：
  - **浏览≠执行目标**：`browseAsset analytics-prod` 只切对象树上下文，执行绑定 assetID 保持 orders-prod（`TestN30BrowseVsExecBinding`）。
  - **生产提示 + 只读**：orders-prod env=prod、readOnly=true（`TestN30ProdReadOnlyFlag`）。
  - **running 禁用**：运行中二次 run 被拒、RunID/状态不变（`TestN30RunGate`）；空目标拒绝、单语句正常启动（`TestN30EmptyTargetRejected`）。
- 结论：两连接独立切换对象树/执行绑定、生产提示、运行禁用正确；实际只读在回环验证；执行服务归 Core（未改）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 PG16 回环 + mock 执行；默认 GDI。

## 已验

- LOOPBACK `checks/D5-loopback.log`（分页/乒乓 PASS）。
- INJECT `checks/D5-dualtarget.log`（4 PASS）：浏览/执行分离、只读标识、运行门禁、空目标。

## 分层

- 真库只读：LOOPBACK。UI 绑定/门禁：INJECT。执行服务语义：Core（D4/D25 真库）。

## 参考（R05 执行目标/只读）

- 参考 R05 连接/执行绑定；采纳：浏览≠执行、只读标识、运行门禁。

## 命令与退出码

```
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run 'TestLiveLoopbackCatalogPaging|TestLiveLoopbackPing' -v   # 0，2 PASS
go test ./cmd/opstool/ -run 'TestN30BrowseVsExecBinding|TestN30ProdReadOnlyFlag|TestN30RunGate|TestN30EmptyTargetRejected' -v   # 0，4 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（执行入口归 Core）。新增 `cmd/opstool/ui_night30_sql_dualtarget_windows_test.go`（4 用例）。
