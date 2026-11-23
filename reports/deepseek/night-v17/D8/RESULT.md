# D8 · SQL 只读下的复合语句边界 · RESULT

Status: PASS

Evidence: INJECT|checks/D8-boundary-tests.log
Evidence: LOOPBACK|checks/D8-loopback-readonly.log

## 结论

- 复合语句边界以 INJECT 实测 PASS：含**行/块注释、带引号分号 `'a;b'`、dollar-quote `$$x;y$$`** 的脚本按边界正确切分为 3 条（注释/引号/dollar 内分号不误切）；**选区命中单条语句** `SplitAll(sel)==1`（允许执行），**跨多语句选区** `SplitAll≥2`（按 `runCurrent` 口径被拒「请选择一条 SQL 语句后再运行」）；光标在第 1/2/3 条内分别 `Locate` 到对应语句（编辑器选区定位口径）。
- 数据库强制只读以 LOOPBACK 实测 PASS：只读角色合法 SELECT 成功、DML 被拒（`TestLiveLoopbackWriteDenied`），区分“编辑器选区定位（客户端切分）”与“数据库强制只读（服务端拒绝）”。恶意复合写（CTE 写）仍由服务端只读强制拒绝（前序 v15/v16 CTE 证据引用）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1；嵌入式 PostgreSQL 16 回环；合成 SQL。

## 已验（INJECT，`checks/D8-boundary-tests.log`，3 PASS）

- `TestD8StatementBoundaries`：`-- 头注释; …; SELECT 'a;b'; /*块;注释*/ SELECT $$x;y$$` → SplitAll=3，第2条含 `'a;b'`、第3条含 `$$x;y$$`。
- `TestD8SelectionSingleVsMulti`：单条选区 SplitAll=1（可执行）；跨条选区 SplitAll≥2（拒绝口径）。
- `TestD8LocateByCursor`：三条语句内光标均 Locate 到对应 Start。

## 真实真库（LOOPBACK，`checks/D8-loopback-readonly.log`）

- `TestLiveLoopbackReadOnlySelect` PASS（7.21s）：只读角色合法 SELECT 通过。
- `TestLiveLoopbackWriteDenied` PASS（7.49s）：DML 被服务端只读拒绝（库状态不变）。

## 保留 / DevTools 适配（R05）

- 参考 DevTools R05。落点：`internal/core/sqltext`（`SplitAll`/`Locate`/`scan` 含注释/引号/dollar-quote/嵌套块注释/UTF-8 偏移）、`ops_windows.go runCurrent`（选区单条校验）、`target.ReadOnly`（服务端只读）。接口核心（sqltext）无缺陷，无需交 Codex。

## 预期 vs 实际

- 预期：只读库对含注释/带引号分号/多语句边界的选择执行——允许读结果、拒绝写后查库状态并合法重试；区分编辑器选区定位与数据库只读。
- 实际：边界切分/单选执行/多选拒绝/光标定位（INJECT）+ 只读 SELECT/写拒绝（LOOPBACK）全部成立。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD8StatementBoundaries|TestD8SelectionSingleVsMulti|TestD8LocateByCursor' -v   # exit 0，3 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run 'TestLiveLoopbackReadOnlySelect|TestLiveLoopbackWriteDenied' -count=1 -v   # exit 0，2 PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v17_sql_readonlyboundary_windows_test.go`（3 用例）。无产品源码改动、无共享改动。
