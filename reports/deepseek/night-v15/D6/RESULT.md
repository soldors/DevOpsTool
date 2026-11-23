# D6 · 连接选择与执行态边界 · RESULT

Status: PASS

Evidence: INJECT|checks/D6-connexec-tests.log
Evidence: LOOPBACK|checks/D6-loopback-readonly.log

## 结论

- 两隔离资产的 **浏览(browse) 与 执行(assetID) 分别绑定**、SQL 活动期(running/connecting/canceling) **冻结连接选择**、停止(done/idle)后 **重新绑定成功**、错误/空成功/取消/超时终态标签互异 —— INJECT 实测 PASS。
- 真库 **只读 SELECT** 与 **写拒绝（DML 被拒）** 以 LOOPBACK 实测 PASS，作为执行态与只读边界的真实真库支撑。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；回环 PostgreSQL 16（`OPSTOOL_PG_LIVE=1`）。

## 已验（INJECT，`checks/D6-connexec-tests.log`，7 PASS）

- `TestD6BrowseExecBindingSeparate`：`connPickerChoose` 切换执行目标只改 `assetID`、**不改 `browse`**（浏览上下文独立）；切换后 `result=nil`、`view` 重置(selected=-1,page=1)。
- `TestD6FrozenWhileActive`：running/connecting/canceling 三态 `sqlConnectionFrozen=true` 且 `connPickerChoose` 拒绝、绑定不变。
- `TestD6RebindAfterStop`：done 非冻结，停止后可重新绑定成功。
- `TestD6TerminalStatesDistinct`：`status.label()` — 成功/失败/已取消/超时/未运行 互异。
- 复用 `TestV601ConnPickerChooseBindsAndResets`（选择绑定+重置）、`TestV601ConnPickerFrozenWhileRunning`（运行冻结）、`TestV601ConnPickerOpenClose`（开合）。

## 真实真库（LOOPBACK，`checks/D6-loopback-readonly.log`）

- `TestLiveLoopbackReadOnlySelect` PASS（7.16s）：只读角色合法 SELECT。
- `TestLiveLoopbackWriteDenied` PASS（7.50s）：只读角色 DML 被拒（错误归属到该会话、不污染其它）。

## 保留 / DevTools 适配（R01/R05）

- 参考 DevTools R01（对象/连接）、R05。
- 本项落点：`cmd/opstool/ui_v6_sql_connpicker_windows.go`（`connPickerChoose` 绑定+重置+冻结拒绝、`sqlConnectionFrozen`、`sqlConnOptions`、开合）、`app_windows.go status.label`、`onRunEvent` 终态归属（按 sessionID+runID）。行为符合预期，无串页/误绑缺陷需修。

## 预期 vs 实际

- 预期：两隔离资产浏览/执行分别绑定，活动期冻结，停止后重绑；错误/空/只读拒绝分别核实事件与消息归属；记录 SessionID/目标ID/只读状态/终态/控件可操作。
- 实际：绑定分离、冻结、重绑、终态标签、真库只读/写拒绝全部满足。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD6BrowseExecBindingSeparate|TestD6FrozenWhileActive|TestD6RebindAfterStop|TestD6TerminalStatesDistinct|TestV601ConnPickerChooseBindsAndResets|TestV601ConnPickerFrozenWhileRunning|TestV601ConnPickerOpenClose' -v   # exit 0，7 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run 'TestLiveLoopbackReadOnlySelect|TestLiveLoopbackWriteDenied' -count=1 -v                                                                                                            # exit 0，2 PASS
```

## 补测（前台，非必需逻辑）

- 独占前台实际点连接下拉、运行中观察下拉冻结（置灰/提示）、停止后重新选择并运行新目标；截图佐证（绑定/冻结逻辑已充分 INJECT 验证）。

## 源码改动

- 仅新增 owned 测试 `cmd/opstool/ui_v15_sql_connexec_windows_test.go`（4 用例）；不改产品行为、不改共享路由。
