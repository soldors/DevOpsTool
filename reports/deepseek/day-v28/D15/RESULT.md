# D15 · 对象浏览与生产只读目标绑定 · RESULT

Status: PASS

Evidence: INJECT|checks/D15-dualtarget.log

## 结论

- 对象浏览与执行目标绑定、运行门禁（`interaction_windows.go browseAsset` + `ops_windows.go runCurrent`，共享执行入口只读验证，未改）：
  - **浏览独立于执行目标**：`browseAsset("analytics-prod")` 只改浏览上下文，执行目标 `assetID` 保持 `orders-prod`（`TestD28BrowseKeepsExecTarget`）。
  - **只读目标标识**：内置生产资产 `orders-prod` `readOnly=true`，UI 只读标识（`sqlTargetCaption` 追加「· 只读」）（`TestD28ReadOnlyTargetFlag`）。
  - **运行门禁**：`runningSession != -1` 时二次运行被拒（不启动第二个、不改 RunID/状态）（`TestD28RunGatingRunning`）。
  - **空目标拒绝 + 单语句启动 RunID 归属**：空 assetID 不运行；单语句 `runCurrent` → runningSession=会话、RunID 由 mock 分配归属会话（`TestD28RunTargetAndRunID`）。
- 结论：浏览/绑定分离、只读标识、运行门禁、RunID 归属正确，无产品缺陷（执行服务归 Core，本线只读回归）。多语句**选区**拒绝属 D4/D2 选区解析范围（本项无 pane 选择不覆盖）。
- **真实只读目标 F5/Ctrl+Enter 到回环查询服务**的服务契约与真实库执行结果属 Core/回环（D4/D20 串联）；本项覆盖 UI 绑定/门禁/RunID 层。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；内置资产 + mock 执行。

## 已验（INJECT，`checks/D15-dualtarget.log`，4 PASS）

- 见上：浏览保目标、只读标识、运行门禁、空目标/单语句 RunID。

## 口径

- 浏览 `browseAsset` 改 `s.browse`；执行目标 `s.assetID`；只读来自资产 `readOnly`。`runCurrent` 门禁：running、空目标、多语句选区；RunID 由执行服务分配并归属会话。

## 参考（R05 执行/目标绑定）

- 参考执行目标/只读绑定；采纳：浏览≠执行目标、只读标识、运行门禁、RunID 归属。实际采用点：`interaction_windows.go browseAsset`、`ops_windows.go runCurrent`（共享执行，未改）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28BrowseKeepsExecTarget|TestD28ReadOnlyTargetFlag|TestD28RunGatingRunning|TestD28RunTargetAndRunID' -v   # 0，4 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（执行入口归 Core，未改）。新增 `cmd/opstool/ui_v28_sql_dualtarget_windows_test.go`（4 用例）。
